package speech

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestParseLanguage(t *testing.T) {
	for _, tt := range []struct {
		in string
		ok bool
	}{
		{"de", true}, {"en", true}, {"", false}, {"DE", false}, {"deu", false}, {"d", false}, {"d1", false}, {"ü1", false},
	} {
		l, err := ParseLanguage(tt.in)
		if (err == nil) != tt.ok {
			t.Errorf("ParseLanguage(%q) error = %v, want ok=%v", tt.in, err, tt.ok)
		}
		if tt.ok && l.String() != tt.in {
			t.Errorf("ParseLanguage(%q).String() = %q", tt.in, l)
		}
		if !tt.ok && (!errors.Is(err, ErrInvalidLanguage) || !l.IsZero()) {
			t.Errorf("ParseLanguage(%q) = %v, %v; want zero and ErrInvalidLanguage", tt.in, l, err)
		}
	}
}

func TestParseVoice(t *testing.T) {
	for _, tt := range []struct {
		in          string
		model, name string
		ok          bool
	}{
		{"speaches-ai/piper-de_DE-thorsten-medium:thorsten", "speaches-ai/piper-de_DE-thorsten-medium", "thorsten", true},
		{"m:v", "m", "v", true},
		{"no-voice", "", "", false},
		{":v", "", "", false},
		{"m:", "", "", false},
		{"m:v:x", "", "", false},
		{"m odel:v", "", "", false},
		{"m:v\n", "", "", false},
	} {
		v, err := ParseVoice(tt.in)
		if (err == nil) != tt.ok {
			t.Errorf("ParseVoice(%q) error = %v, want ok=%v", tt.in, err, tt.ok)
			continue
		}
		if v.Model() != tt.model || v.Name() != tt.name {
			t.Errorf("ParseVoice(%q) = %q %q, want %q %q", tt.in, v.Model(), v.Name(), tt.model, tt.name)
		}
		if tt.ok && v.String() != tt.in {
			t.Errorf("ParseVoice(%q).String() = %q", tt.in, v)
		}
	}
}

func TestParseText(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want error
	}{
		{"sentence", "Hallo Jan.", nil},
		{"exactly the limit", strings.Repeat("ä", MaxTextRunes), nil},
		{"one over the limit", strings.Repeat("ä", MaxTextRunes+1), ErrTextTooLong},
		{"empty", "", ErrEmptyText},
		{"only spaces", " \n\t ", ErrEmptyText},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			text, err := ParseText(tt.in)
			if !errors.Is(err, tt.want) {
				t.Fatalf("err = %v, want %v", err, tt.want)
			}
			if (err != nil) != text.IsZero() {
				t.Errorf("IsZero() = %v with err %v", text.IsZero(), err)
			}
		})
	}
	text, _ := ParseText("Mein geheimer Satz.")
	for _, out := range []string{text.String(), fmt.Sprint(text), fmt.Sprintf("%v %+v %#v", text, struct{ T Text }{text}, text)} {
		if strings.Contains(out, "geheim") {
			t.Errorf("Text prints its content: %q", out)
		}
	}
	if text.String() != "[text, 19 characters]" {
		t.Errorf("String() = %q", text.String())
	}
}

func TestParseSpeed(t *testing.T) {
	for _, tt := range []struct {
		in float64
		ok bool
	}{{1, true}, {0.25, true}, {4, true}, {0.24, false}, {4.01, false}, {0, false}, {-1, false}} {
		s, err := ParseSpeed(tt.in)
		if (err == nil) != tt.ok {
			t.Errorf("ParseSpeed(%v) error = %v, want ok=%v", tt.in, err, tt.ok)
		}
		if tt.ok && s.Float() != tt.in {
			t.Errorf("ParseSpeed(%v).Float() = %v", tt.in, s.Float())
		}
	}
	if NormalSpeed().Float() != 1 {
		t.Errorf("NormalSpeed() = %v", NormalSpeed().Float())
	}
}

func TestParseSampleRate(t *testing.T) {
	for _, tt := range []struct {
		in int
		ok bool
	}{{22050, true}, {8000, true}, {48000, true}, {7999, false}, {48001, false}, {0, false}} {
		if _, err := ParseSampleRate(tt.in); (err == nil) != tt.ok {
			t.Errorf("ParseSampleRate(%d) error = %v, want ok=%v", tt.in, err, tt.ok)
		}
	}
}

func TestNewAudio(t *testing.T) {
	rate, _ := ParseSampleRate(8000)
	if _, err := NewAudio(SampleRate{}, nil); !errors.Is(err, ErrInvalidAudio) {
		t.Errorf("no rate: err = %v", err)
	}
	if _, err := NewAudio(rate, []byte{1, 2, 3}); !errors.Is(err, ErrInvalidAudio) {
		t.Errorf("odd length: err = %v", err)
	}
	pcm := make([]byte, 16000) // 8000 samples
	a, err := NewAudio(rate, pcm)
	if err != nil {
		t.Fatal(err)
	}
	if a.Duration() != time.Second || a.Len() != 16000 {
		t.Errorf("Duration() = %v, Len() = %d", a.Duration(), a.Len())
	}
	pcm[0] = 9
	if a.PCM()[0] != 0 {
		t.Error("NewAudio kept the caller's slice")
	}
	out := a.PCM()
	out[1] = 9
	if a.PCM()[1] != 0 {
		t.Error("PCM() returned the internal slice")
	}
}
