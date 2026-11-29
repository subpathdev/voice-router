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

// ErrSynthesis wraps a failure of the Synthesizer. Adapters wrap it too.
var ErrSynthesis = errors.New("speech synthesis failed")

// Defaults of the options.
const (
	DefaultMinConfidence = 0.7
	DefaultMinWords      = 3
	DefaultPause         = 150 * time.Millisecond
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
	Speak(ctx context.Context, text Text, speed Speed) (Speech, error)
}

// Option changes one of the language rule's thresholds or the pause.
type Option func(*service)

// WithMinConfidence is how sure the detector must be (0 to 1) to leave the fallback
// language. Default DefaultMinConfidence. A plain float: 0 is a valid threshold, so a
// value type would have no zero value to reject. NewService checks the range.
func WithMinConfidence(x float64) Option { return func(s *service) { s.minConfidence = x } }

// WithMinWords is how many words a sentence needs to leave the fallback language.
// Default DefaultMinWords; 0 turns the check off. NewService rejects a negative count.
func WithMinWords(n int) Option { return func(s *service) { s.minWords = n } }

// WithPause is the silence put between two runs in different languages, 0 to 2 s.
// Default DefaultPause.
func WithPause(d time.Duration) Option { return func(s *service) { s.pauseLength = d } }

type service struct {
	detector      Detector
	synthesizer   Synthesizer
	voices        map[Language]Voice
	fallback      Language
	rate          SampleRate
	minConfidence float64
	minWords      int
	pauseLength   time.Duration
	pause         Audio
}

// NewService returns the Service. voices maps each language to its voice (at least the
// fallback's; the detector should know the same languages); fallback is used for unsure
// or short sentences and for languages without a voice; rate is asked of the
// Synthesizer and returned.
func NewService(d Detector, s Synthesizer, voices map[Language]Voice, fallback Language, rate SampleRate, opts ...Option) (Service, error) {
	if d == nil || s == nil {
		return nil, errors.New("speech: a Detector and a Synthesizer are required")
	}
	if rate.IsZero() {
		return nil, errors.New("speech: no sample rate")
	}
	svc := &service{
		detector:      d,
		synthesizer:   s,
		voices:        make(map[Language]Voice, len(voices)),
		fallback:      fallback,
		rate:          rate,
		minConfidence: DefaultMinConfidence,
		minWords:      DefaultMinWords,
		pauseLength:   DefaultPause,
	}
	for l, v := range voices {
		if l.IsZero() || v.IsZero() {
			return nil, errors.New("speech: a voice entry has no language or no voice")
		}
		svc.voices[l] = v
	}
	if _, ok := svc.voices[fallback]; fallback.IsZero() || !ok {
		return nil, fmt.Errorf("speech: no voice for the fallback language %q", fallback)
	}
	for _, o := range opts {
		o(svc)
	}
	if svc.minConfidence < 0 || svc.minConfidence > 1 {
		return nil, fmt.Errorf("speech: min confidence %v is not between 0 and 1", svc.minConfidence)
	}
	if svc.minWords < 0 {
		return nil, fmt.Errorf("speech: min words %d is negative", svc.minWords)
	}
	if svc.pauseLength < 0 || svc.pauseLength > 2*time.Second {
		return nil, fmt.Errorf("speech: pause %v is not between 0 and 2s", svc.pauseLength)
	}
	samples := int(svc.pauseLength * time.Duration(rate.Hz()) / time.Second)
	pause, err := NewAudio(rate, make([]byte, 2*samples))
	if err != nil {
		return nil, err
	}
	svc.pause = pause
	return svc, nil
}

// Speak cuts the text into sentences, gives each a language, and joins the audio of
// each run of one language, with a short pause where the language changes.
func (s *service) Speak(ctx context.Context, text Text, speed Speed) (Speech, error) {
	if text.IsZero() {
		return Speech{}, ErrEmptyText
	}
	if speed.IsZero() {
		return Speech{}, ErrInvalidSpeed
	}
	runs := s.plan(text.s)
	if len(runs) == 0 {
		return Speech{}, ErrEmptyText
	}
	var pcm []byte
	segments := make([]Segment, 0, len(runs))
	for i, r := range runs {
		audio, err := s.synthesizer.Synthesize(ctx, Utterance{
			Voice: s.voices[r.lang],
			Text:  r.text,
			Rate:  s.rate,
			Speed: speed,
		})
		if err != nil {
			return Speech{}, fmt.Errorf("segment %d of %d (%s): %w", i+1, len(runs), r.lang, err)
		}
		if audio.Rate() != s.rate {
			return Speech{}, fmt.Errorf("%w: got audio at %s, asked for %s", ErrSynthesis, audio.Rate(), s.rate)
		}
		if i > 0 {
			pcm = append(pcm, s.pause.pcm...)
		}
		pcm = append(pcm, audio.pcm...)
		segments = append(segments, Segment{Language: r.lang, Runes: utf8.RuneCountInString(r.text)})
	}
	return Speech{Audio: Audio{rate: s.rate, pcm: pcm}, Segments: segments}, nil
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
	if countWords(sentence) < s.minWords {
		return s.fallback
	}
	g, ok := s.detector.Detect(sentence)
	if !ok || g.Confidence < s.minConfidence {
		return s.fallback
	}
	if _, ok := s.voices[g.Language]; !ok {
		return s.fallback
	}
	return g.Language
}
