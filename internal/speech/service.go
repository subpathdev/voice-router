// Package speech is the domain of the voice router: it cuts a text into sentences,
// decides the language of each, and has each run of sentences in one language spoken
// by that language's voice. It knows nothing about HTTP, speaches or the detector
// library; those are behind the Detector and Synthesizer ports.
package speech

import (
	"context"
	"errors"
	"fmt"
	"time"
	"unicode/utf8"
)

// MaxInputRunes is the longest text one request may carry (OpenAI's limit).
const MaxInputRunes = 4096

// Errors from Speak.
var (
	ErrEmptyInput   = errors.New("input is empty")
	ErrInputTooLong = fmt.Errorf("input is longer than %d characters", MaxInputRunes)
	// ErrSynthesis wraps a failure of the Synthesizer. Adapters wrap it too.
	ErrSynthesis = errors.New("speech synthesis failed")
)

// Guess is a detector's best language for a text and how sure it is (0 to 1).
// A plain result struct: it carries no rule of its own.
type Guess struct {
	Language   Language
	Confidence float64
}

// Detector guesses the language of a sentence. It must not log or send the text anywhere.
type Detector interface {
	// Detect returns the most likely language, or false if it can't tell.
	Detect(text string) (Guess, bool)
}

// Utterance is one call to the Synthesizer. A plain input struct.
type Utterance struct {
	Voice Voice
	Text  string
	Rate  SampleRate
	Speed Speed
}

// Synthesizer speaks a text with one voice. It must not log the text.
type Synthesizer interface {
	// Synthesize returns the audio at u.Rate. Errors wrap ErrSynthesis.
	Synthesize(ctx context.Context, u Utterance) (Audio, error)
}

// Settings configure the Service. A plain config struct, checked by NewService.
type Settings struct {
	// Voices maps each language to its voice. The detector should know the same languages.
	Voices map[Language]Voice
	// Fallback is used when a sentence's language is unsure, too short, or has no voice.
	Fallback Language
	// MinConfidence is how sure the detector must be (0 to 1) to leave Fallback.
	MinConfidence float64
	// MinWords is how many words a sentence needs to leave Fallback.
	MinWords int
	// Rate is the sample rate asked of the Synthesizer and returned.
	Rate SampleRate
	// Pause is the silence put between two runs in different languages.
	Pause time.Duration
}

// Request is one text to speak. A plain input struct, checked by Speak.
type Request struct {
	Text  string
	Speed Speed
}

// Segment is a run of sentences spoken in one language, as reported in Speech.
type Segment struct {
	Language Language
	Runes    int
}

// Speech is the result of Speak: the audio and, for metrics and logs, the segments
// (their language and length, never their text).
type Speech struct {
	Audio    Audio
	Segments []Segment
}

// Service speaks texts that mix languages.
type Service interface {
	Speak(ctx context.Context, req Request) (Speech, error)
}

type service struct {
	detector    Detector
	synthesizer Synthesizer
	settings    Settings
	pause       Audio
}

// NewService checks the settings and returns the Service.
func NewService(d Detector, s Synthesizer, cfg Settings) (Service, error) {
	if d == nil || s == nil {
		return nil, errors.New("speech: a Detector and a Synthesizer are required")
	}
	if cfg.Rate.IsZero() {
		return nil, errors.New("speech: no sample rate")
	}
	if cfg.MinConfidence < 0 || cfg.MinConfidence > 1 {
		return nil, fmt.Errorf("speech: min confidence %v is not between 0 and 1", cfg.MinConfidence)
	}
	if cfg.MinWords < 0 {
		return nil, fmt.Errorf("speech: min words %d is negative", cfg.MinWords)
	}
	if cfg.Pause < 0 || cfg.Pause > 2*time.Second {
		return nil, fmt.Errorf("speech: pause %v is not between 0 and 2s", cfg.Pause)
	}
	voices := make(map[Language]Voice, len(cfg.Voices))
	for l, v := range cfg.Voices {
		if l.IsZero() || v.IsZero() {
			return nil, errors.New("speech: a voice entry has no language or no voice")
		}
		voices[l] = v
	}
	if _, ok := voices[cfg.Fallback]; !ok {
		return nil, fmt.Errorf("speech: no voice for the fallback language %q", cfg.Fallback)
	}
	cfg.Voices = voices
	samples := int(cfg.Pause * time.Duration(cfg.Rate.Hz()) / time.Second)
	pause, err := NewAudio(cfg.Rate, make([]byte, 2*samples))
	if err != nil {
		return nil, err
	}
	return &service{detector: d, synthesizer: s, settings: cfg, pause: pause}, nil
}

// Speak cuts the text into sentences, gives each a language, and joins the audio of
// each run of one language, with a short pause where the language changes.
func (s *service) Speak(ctx context.Context, req Request) (Speech, error) {
	if req.Speed.IsZero() {
		return Speech{}, ErrInvalidSpeed
	}
	if utf8.RuneCountInString(req.Text) > MaxInputRunes {
		return Speech{}, ErrInputTooLong
	}
	runs := s.plan(req.Text)
	if len(runs) == 0 {
		return Speech{}, ErrEmptyInput
	}
	var pcm []byte
	segments := make([]Segment, 0, len(runs))
	for i, r := range runs {
		audio, err := s.synthesizer.Synthesize(ctx, Utterance{
			Voice: s.settings.Voices[r.lang],
			Text:  r.text,
			Rate:  s.settings.Rate,
			Speed: req.Speed,
		})
		if err != nil {
			return Speech{}, fmt.Errorf("segment %d of %d (%s): %w", i+1, len(runs), r.lang, err)
		}
		if audio.Rate() != s.settings.Rate {
			return Speech{}, fmt.Errorf("%w: got audio at %s, asked for %s", ErrSynthesis, audio.Rate(), s.settings.Rate)
		}
		if i > 0 {
			pcm = append(pcm, s.pause.pcm...)
		}
		pcm = append(pcm, audio.pcm...)
		segments = append(segments, Segment{Language: r.lang, Runes: utf8.RuneCountInString(r.text)})
	}
	return Speech{Audio: Audio{rate: s.settings.Rate, pcm: pcm}, Segments: segments}, nil
}

type run struct {
	lang Language
	text string
}

// plan splits the text into sentences, gives each a language and joins neighbours in
// the same language, so each run is one Synthesizer call (Piper reads a run of
// sentences more naturally than single ones).
func (s *service) plan(text string) []run {
	var runs []run
	for _, sentence := range splitSentences(text) {
		lang := s.language(sentence)
		if n := len(runs); n > 0 && runs[n-1].lang == lang {
			runs[n-1].text += " " + sentence
			continue
		}
		runs = append(runs, run{lang: lang, text: sentence})
	}
	return runs
}

// language is the rule for one sentence: the detected language if the detector is sure
// enough, the sentence long enough and there is a voice for it; else the fallback.
func (s *service) language(sentence string) Language {
	if countWords(sentence) < s.settings.MinWords {
		return s.settings.Fallback
	}
	g, ok := s.detector.Detect(sentence)
	if !ok || g.Confidence < s.settings.MinConfidence {
		return s.settings.Fallback
	}
	if _, ok := s.settings.Voices[g.Language]; !ok {
		return s.settings.Fallback
	}
	return g.Language
}
