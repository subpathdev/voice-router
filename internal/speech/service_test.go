package speech

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

var (
	de       = mustLanguage("de")
	en       = mustLanguage("en")
	fr       = mustLanguage("fr")
	deVoice  = mustVoice("piper-de:thorsten")
	enVoice  = mustVoice("piper-en:ryan")
	testRate = mustRate(8000)
)

func mustLanguage(s string) Language {
	l, err := ParseLanguage(s)
	if err != nil {
		panic(err)
	}
	return l
}

func mustVoice(s string) Voice {
	v, err := ParseVoice(s)
	if err != nil {
		panic(err)
	}
	return v
}

func mustRate(hz int) SampleRate {
	r, err := ParseSampleRate(hz)
	if err != nil {
		panic(err)
	}
	return r
}

// fakeDetector answers from a table; sentences not in it are unknown.
type fakeDetector map[string]Guess

func (f fakeDetector) Detect(text string) (Guess, bool) {
	g, ok := f[text]
	return g, ok
}

// fakeSynth records each utterance and returns one sample per rune, valued 1 for the
// German voice and 2 for any other, so the joined audio shows the order.
type fakeSynth struct {
	calls []Utterance
	err   error
	rate  SampleRate // returned rate; zero means the asked rate
}

func (f *fakeSynth) Synthesize(_ context.Context, u Utterance) (Audio, error) {
	f.calls = append(f.calls, u)
	if f.err != nil {
		return Audio{}, f.err
	}
	v := byte(2)
	if u.Voice == deVoice {
		v = 1
	}
	n := len([]rune(u.Text))
	pcm := make([]byte, 0, 2*n)
	for range n {
		pcm = append(pcm, v, 0)
	}
	rate := u.Rate
	if !f.rate.IsZero() {
		rate = f.rate
	}
	return NewAudio(rate, pcm)
}

func voices() map[Language]Voice { return map[Language]Voice{de: deVoice, en: enVoice} }

// testPause is 8 samples at 8000 Hz.
var testPause = WithPause(time.Millisecond)

func mustText(t *testing.T, s string) Text {
	t.Helper()
	text, err := ParseText(s)
	if err != nil {
		t.Fatal(err)
	}
	return text
}

func TestLanguageRule(t *testing.T) {
	sure := func(l Language) Guess { return Guess{Language: l, Confidence: 0.95} }
	tests := []struct {
		name     string
		sentence string
		guess    *Guess
		want     Language
	}{
		{"sure English", "This is a test.", &Guess{en, 0.78}, en},
		{"exactly at the threshold", "This is a test.", &Guess{en, 0.7}, en},
		{"unsure English", "Das Meeting ist heute.", &Guess{en, 0.52}, de},
		{"sure German", "Das ist ein Test.", &Guess{de, 0.99}, de},
		{"too short", "Of course.", &Guess{en, 0.99}, de},
		{"three words is enough", "Turn it on.", &Guess{en, 0.9}, en},
		{"detector can't tell", "Xyz abc def.", nil, de},
		{"language without a voice", "Je ne sais pas.", ptr(sure(fr)), de},
		{"numbers aren't words", "Es sind 21 Grad.", &Guess{en, 0.99}, en},
		{"numbers alone are short", "1 2 3 4 ok.", &Guess{en, 0.99}, de},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			det := fakeDetector{}
			if tt.guess != nil {
				det[tt.sentence] = *tt.guess
			}
			svc := newTestService(t, det, &fakeSynth{})
			if got := svc.language(tt.sentence); got != tt.want {
				t.Errorf("language(%q) = %s, want %s", tt.sentence, got, tt.want)
			}
		})
	}
}

func ptr[T any](v T) *T { return &v }

func TestPlanJoinsRunsOfOneLanguage(t *testing.T) {
	det := fakeDetector{
		"Hallo Jan, hier ist es.":  {de, 0.99},
		"Ich habe nachgeschaut.":   {de, 0.99},
		"The pod restarted twice.": {en, 0.91},
		"It is fine now.":          {en, 0.8},
		"Noch Fragen?":             {de, 0.9},
	}
	svc := newTestService(t, det, &fakeSynth{})
	got := svc.plan("Hallo Jan, hier ist es. Ich habe nachgeschaut. The pod restarted twice. It is fine now. Noch Fragen?")
	want := []run{
		{de, "Hallo Jan, hier ist es. Ich habe nachgeschaut."},
		{en, "The pod restarted twice. It is fine now."},
		{de, "Noch Fragen?"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("plan\n got %v\nwant %v", got, want)
	}
}

func TestSpeak(t *testing.T) {
	det := fakeDetector{"This is English.": {en, 0.9}}
	synth := &fakeSynth{}
	svc := newTestService(t, det, synth)
	speed, _ := ParseSpeed(1.5)

	out, err := svc.Speak(context.Background(), mustText(t, "Hallo. This is English."), speed)
	if err != nil {
		t.Fatal(err)
	}
	if len(synth.calls) != 2 {
		t.Fatalf("got %d calls, want 2", len(synth.calls))
	}
	for i, want := range []Utterance{
		{Voice: deVoice, Text: "Hallo.", Rate: testRate, Speed: speed},
		{Voice: enVoice, Text: "This is English.", Rate: testRate, Speed: speed},
	} {
		if synth.calls[i] != want {
			t.Errorf("call %d = %+v, want %+v", i, synth.calls[i], want)
		}
	}
	// 6 German samples, 8 samples of pause, 16 English samples.
	want := strings.Repeat("\x01\x00", 6) + strings.Repeat("\x00\x00", 8) + strings.Repeat("\x02\x00", 16)
	if got := string(out.Audio.PCM()); got != want {
		t.Errorf("audio = %q\nwant %q", got, want)
	}
	if out.Audio.Rate() != testRate {
		t.Errorf("rate = %v", out.Audio.Rate())
	}
	wantSegs := []Segment{{de, 6}, {en, 16}}
	if !slices.Equal(out.Segments, wantSegs) {
		t.Errorf("segments = %v, want %v", out.Segments, wantSegs)
	}
}

func TestSpeakErrors(t *testing.T) {
	synthErr := errors.New("boom")
	hallo := mustText(t, "Hallo.")
	tests := []struct {
		name  string
		text  Text
		speed Speed
		synth *fakeSynth
		want  error
	}{
		{"zero text", Text{}, NormalSpeed(), &fakeSynth{}, ErrEmptyText},
		{"zero speed", hallo, Speed{}, &fakeSynth{}, ErrInvalidSpeed},
		{"synthesizer fails", hallo, NormalSpeed(), &fakeSynth{err: synthErr}, synthErr},
		{"wrong sample rate", hallo, NormalSpeed(), &fakeSynth{rate: mustRate(16000)}, ErrSynthesis},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := newTestService(t, fakeDetector{}, tt.synth)
			if _, err := svc.Speak(context.Background(), tt.text, tt.speed); !errors.Is(err, tt.want) {
				t.Errorf("err = %v, want %v", err, tt.want)
			}
		})
	}
	t.Run("text of only a list number", func(t *testing.T) {
		svc := newTestService(t, fakeDetector{}, &fakeSynth{})
		if _, err := svc.Speak(context.Background(), mustText(t, "42."), NormalSpeed()); err != nil {
			t.Errorf("err = %v", err)
		}
	})
}

func TestNewServiceChecks(t *testing.T) {
	tests := []struct {
		name     string
		voices   map[Language]Voice
		fallback Language
		rate     SampleRate
		opts     []Option
	}{
		{"no rate", voices(), de, SampleRate{}, nil},
		{"fallback without voice", voices(), fr, testRate, nil},
		{"no fallback", voices(), Language{}, testRate, nil},
		{"zero voice", map[Language]Voice{de: deVoice, fr: {}}, de, testRate, nil},
		{"confidence above 1", voices(), de, testRate, []Option{WithMinConfidence(1.1)}},
		{"negative confidence", voices(), de, testRate, []Option{WithMinConfidence(-0.1)}},
		{"negative words", voices(), de, testRate, []Option{WithMinWords(-1)}},
		{"long pause", voices(), de, testRate, []Option{WithPause(3 * time.Second)}},
		{"negative pause", voices(), de, testRate, []Option{WithPause(-time.Millisecond)}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := NewService(fakeDetector{}, &fakeSynth{}, tt.voices, tt.fallback, tt.rate, tt.opts...); err == nil {
				t.Error("NewService accepted it")
			}
		})
	}
	if _, err := NewService(nil, &fakeSynth{}, voices(), de, testRate); err == nil {
		t.Error("NewService accepted a nil detector")
	}
	t.Run("defaults", func(t *testing.T) {
		svc, err := NewService(fakeDetector{}, &fakeSynth{}, voices(), de, testRate)
		if err != nil {
			t.Fatal(err)
		}
		s := svc.(*service)
		if s.minConfidence != DefaultMinConfidence || s.minWords != DefaultMinWords || s.pause.Duration() != DefaultPause {
			t.Errorf("defaults = %v %v %v", s.minConfidence, s.minWords, s.pause.Duration())
		}
	})
	t.Run("zero thresholds are allowed", func(t *testing.T) {
		if _, err := NewService(fakeDetector{}, &fakeSynth{}, voices(), de, testRate,
			WithMinConfidence(0), WithMinWords(0), WithPause(0)); err != nil {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("keeps its own copy of the voices", func(t *testing.T) {
		v := voices()
		svc, err := NewService(fakeDetector{"This is English.": {en, 0.9}}, &fakeSynth{}, v, de, testRate)
		if err != nil {
			t.Fatal(err)
		}
		delete(v, en)
		if got := svc.(*service).language("This is English."); got != en {
			t.Errorf("language = %s after the caller changed the map", got)
		}
	})
}

func newTestService(t *testing.T, d Detector, s Synthesizer) *service {
	t.Helper()
	svc, err := NewService(d, s, voices(), de, testRate, testPause)
	if err != nil {
		t.Fatal(err)
	}
	return svc.(*service)
}
