// Package config reads the settings from the environment and checks them.
package config

import (
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/subpathdev/voice-router/internal/speech"
)

// Defaults: German as the fallback, Piper's Thorsten for German and Ryan for English.
const (
	DefaultAddr          = ":8080"
	DefaultVoices        = "de=speaches-ai/piper-de_DE-thorsten-medium:thorsten,en=speaches-ai/piper-en_US-ryan-high:ryan"
	DefaultFallback      = "de"
	DefaultMinConfidence = speech.DefaultMinConfidence
	DefaultMinWords      = speech.DefaultMinWords
	DefaultSampleRate    = 22050
	DefaultPause         = speech.DefaultPause
	DefaultTimeout       = 170 * time.Second
)

// Config is the checked settings. A plain config struct: Load has checked every field,
// and the parts with a rule are typed values.
type Config struct {
	Addr        string
	SpeachesURL string
	// Voices maps each language to its voice; Languages lists them, fallback first.
	Voices        map[speech.Language]speech.Voice
	Languages     []speech.Language
	Fallback      speech.Language
	Rate          speech.SampleRate
	MinConfidence float64
	MinWords      int
	Pause         time.Duration
	// Timeout caps one call to speaches, including waking its host.
	Timeout time.Duration
}

// Load reads the environment through getenv (os.Getenv in main):
//
//	LISTEN_ADDR     listen address (:8080)
//	SPEACHES_URL    base URL of speaches, required (e.g. http://10.42.0.1:11436)
//	VOICES          lang=model:voice,... (de=…thorsten…,en=…ryan…)
//	FALLBACK_LANGUAGE   language for unsure or short sentences (de)
//	MIN_CONFIDENCE  detector confidence needed to leave the fallback, 0 to 1 (0.7)
//	MIN_WORDS       words a sentence needs to leave the fallback (3)
//	SAMPLE_RATE     Hz asked of speaches and returned (22050, Piper medium/high)
//	PAUSE           silence where the language changes (150ms)
//	SPEACHES_TIMEOUT  per call to speaches (170s, under the gateway's 180 s)
func Load(getenv func(string) string) (Config, error) {
	get := func(key, def string) string {
		if v := strings.TrimSpace(getenv(key)); v != "" {
			return v
		}
		return def
	}
	var errs []error
	c := Config{Addr: get("LISTEN_ADDR", DefaultAddr)}

	c.SpeachesURL = get("SPEACHES_URL", "")
	if u, err := url.Parse(c.SpeachesURL); c.SpeachesURL == "" || err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		errs = append(errs, fmt.Errorf("SPEACHES_URL: want an http(s) URL, got %q", c.SpeachesURL))
	}

	voices, langs, err := parseVoices(get("VOICES", DefaultVoices))
	if err != nil {
		errs = append(errs, fmt.Errorf("VOICES: %w", err))
	}
	fallback, err := speech.ParseLanguage(get("FALLBACK_LANGUAGE", DefaultFallback))
	if err != nil {
		errs = append(errs, fmt.Errorf("FALLBACK_LANGUAGE: %w", err))
	} else if _, ok := voices[fallback]; voices != nil && !ok {
		errs = append(errs, fmt.Errorf("FALLBACK_LANGUAGE: %q has no voice in VOICES", fallback))
	}
	// Fallback first, so the detector and logs list it first.
	for i, l := range langs {
		if l == fallback {
			langs[0], langs[i] = langs[i], langs[0]
		}
	}

	minConf, err := strconv.ParseFloat(get("MIN_CONFIDENCE", strconv.FormatFloat(DefaultMinConfidence, 'f', -1, 64)), 64)
	if err != nil || minConf < 0 || minConf > 1 {
		errs = append(errs, fmt.Errorf("MIN_CONFIDENCE: want 0 to 1, got %q", getenv("MIN_CONFIDENCE")))
	}
	minWords, err := strconv.Atoi(get("MIN_WORDS", strconv.Itoa(DefaultMinWords)))
	if err != nil || minWords < 0 {
		errs = append(errs, fmt.Errorf("MIN_WORDS: want a whole number >= 0, got %q", getenv("MIN_WORDS")))
	}
	hz, err := strconv.Atoi(get("SAMPLE_RATE", strconv.Itoa(DefaultSampleRate)))
	rate, rerr := speech.ParseSampleRate(hz)
	if err != nil || rerr != nil {
		errs = append(errs, fmt.Errorf("SAMPLE_RATE: want 8000 to 48000, got %q", getenv("SAMPLE_RATE")))
	}
	pause, err := time.ParseDuration(get("PAUSE", DefaultPause.String()))
	if err != nil || pause < 0 || pause > 2*time.Second {
		errs = append(errs, fmt.Errorf("PAUSE: want a duration from 0 to 2s, got %q", getenv("PAUSE")))
	}
	c.Timeout, err = time.ParseDuration(get("SPEACHES_TIMEOUT", DefaultTimeout.String()))
	if err != nil || c.Timeout <= 0 {
		errs = append(errs, fmt.Errorf("SPEACHES_TIMEOUT: want a positive duration, got %q", getenv("SPEACHES_TIMEOUT")))
	}
	if err := errors.Join(errs...); err != nil {
		return Config{}, err
	}
	c.Voices = voices
	c.Languages = langs
	c.Fallback = fallback
	c.Rate = rate
	c.MinConfidence = minConf
	c.MinWords = minWords
	c.Pause = pause
	return c, nil
}

// parseVoices parses "lang=model:voice,lang=model:voice". It needs at least two
// languages, each once.
func parseVoices(s string) (map[speech.Language]speech.Voice, []speech.Language, error) {
	voices := map[speech.Language]speech.Voice{}
	var langs []speech.Language
	for entry := range strings.SplitSeq(s, ",") {
		code, v, ok := strings.Cut(strings.TrimSpace(entry), "=")
		if !ok {
			return nil, nil, fmt.Errorf("entry %q: want lang=model:voice", entry)
		}
		lang, err := speech.ParseLanguage(code)
		if err != nil {
			return nil, nil, err
		}
		voice, err := speech.ParseVoice(v)
		if err != nil {
			return nil, nil, err
		}
		if _, dup := voices[lang]; dup {
			return nil, nil, fmt.Errorf("language %q is listed twice", lang)
		}
		voices[lang] = voice
		langs = append(langs, lang)
	}
	if len(langs) < 2 {
		return nil, nil, errors.New("name at least two languages")
	}
	return voices, langs, nil
}
