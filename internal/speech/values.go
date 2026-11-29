package speech

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
	"unicode"
)

// Errors returned for values that don't pass their rule.
var (
	ErrInvalidLanguage   = errors.New("invalid language")
	ErrInvalidVoice      = errors.New("invalid voice")
	ErrInvalidSpeed      = errors.New("invalid speed")
	ErrInvalidSampleRate = errors.New("invalid sample rate")
	ErrInvalidAudio      = errors.New("invalid audio")
)

// Language is an ISO 639-1 code such as "de" or "en". The zero value is no language.
type Language struct{ code string }

// ParseLanguage accepts a two-letter lowercase ISO 639-1 code.
func ParseLanguage(s string) (Language, error) {
	if len(s) != 2 || s[0] < 'a' || s[0] > 'z' || s[1] < 'a' || s[1] > 'z' {
		return Language{}, fmt.Errorf("%w: %q (want a two-letter ISO 639-1 code)", ErrInvalidLanguage, s)
	}
	return Language{code: s}, nil
}

func (l Language) String() string { return l.code }
func (l Language) IsZero() bool   { return l.code == "" }

// Voice is a speaches TTS model and the voice name sent with it, written "model:voice"
// (for example "speaches-ai/piper-de_DE-thorsten-medium:thorsten"). Piper models have one
// voice each; speaches still requires the name.
type Voice struct{ model, name string }

// ParseVoice parses "model:voice". Neither part may be empty or contain spaces.
func ParseVoice(s string) (Voice, error) {
	model, name, ok := strings.Cut(s, ":")
	if !ok || !validToken(model) || !validToken(name) {
		return Voice{}, fmt.Errorf("%w: %q (want model:voice)", ErrInvalidVoice, s)
	}
	return Voice{model: model, name: name}, nil
}

func validToken(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if unicode.IsSpace(r) || unicode.IsControl(r) || r == ':' {
			return false
		}
	}
	return true
}

func (v Voice) Model() string  { return v.model }
func (v Voice) Name() string   { return v.name }
func (v Voice) String() string { return v.model + ":" + v.name }
func (v Voice) IsZero() bool   { return v.model == "" }

// Speed is the speaking rate, 1 is normal. Piper accepts 0.25 to 4.
type Speed struct{ x float64 }

// NormalSpeed is the speed when a request doesn't set one.
func NormalSpeed() Speed { return Speed{x: 1} }

// ParseSpeed accepts 0.25 to 4.
func ParseSpeed(x float64) (Speed, error) {
	if math.IsNaN(x) || x < 0.25 || x > 4 {
		return Speed{}, fmt.Errorf("%w: %v (want 0.25 to 4)", ErrInvalidSpeed, x)
	}
	return Speed{x: x}, nil
}

func (s Speed) Float() float64 { return s.x }
func (s Speed) IsZero() bool   { return s.x == 0 }

// SampleRate is in Hz, 8000 to 48000 (what speaches resamples to).
type SampleRate struct{ hz int }

// ParseSampleRate accepts 8000 to 48000 Hz.
func ParseSampleRate(hz int) (SampleRate, error) {
	if hz < 8000 || hz > 48000 {
		return SampleRate{}, fmt.Errorf("%w: %d Hz (want 8000 to 48000)", ErrInvalidSampleRate, hz)
	}
	return SampleRate{hz: hz}, nil
}

func (r SampleRate) Hz() int        { return r.hz }
func (r SampleRate) IsZero() bool   { return r.hz == 0 }
func (r SampleRate) String() string { return fmt.Sprintf("%d Hz", r.hz) }

// Audio is mono, signed 16-bit little-endian PCM at one sample rate.
type Audio struct {
	rate SampleRate
	pcm  []byte
}

// NewAudio wraps raw PCM. It keeps its own copy.
func NewAudio(rate SampleRate, pcm []byte) (Audio, error) {
	if rate.IsZero() {
		return Audio{}, fmt.Errorf("%w: no sample rate", ErrInvalidAudio)
	}
	if len(pcm)%2 != 0 {
		return Audio{}, fmt.Errorf("%w: %d bytes is not a whole number of 16-bit samples", ErrInvalidAudio, len(pcm))
	}
	return Audio{rate: rate, pcm: append([]byte(nil), pcm...)}, nil
}

// Rate is the sample rate.
func (a Audio) Rate() SampleRate { return a.rate }

// PCM returns a copy of the samples.
func (a Audio) PCM() []byte { return append([]byte(nil), a.pcm...) }

// Len is the size of the PCM data in bytes.
func (a Audio) Len() int { return len(a.pcm) }

// Duration is how long the audio plays.
func (a Audio) Duration() time.Duration {
	if a.rate.IsZero() {
		return 0
	}
	return time.Duration(len(a.pcm)/2) * time.Second / time.Duration(a.rate.hz)
}

func (a Audio) IsZero() bool { return a.rate.IsZero() }
