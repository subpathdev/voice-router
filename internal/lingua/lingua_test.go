package lingua

import (
	"testing"

	"github.com/subpathdev/voice-router/internal/speech"
)

func lang(t *testing.T, s string) speech.Language {
	t.Helper()
	l, err := speech.ParseLanguage(s)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// Against the real models: clear sentences must come out right and above the default
// threshold (0.7); German sentences full of English words must stay below it, so they
// keep the German voice.
func TestDetect(t *testing.T) {
	de, en := lang(t, "de"), lang(t, "en")
	d, err := New([]speech.Language{de, en})
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		text    string
		want    speech.Language
		minConf float64
		maxConf float64
	}{
		{"Ich habe den Pod neu gestartet.", de, 0.7, 1},
		{"Die Temperatur im Wohnzimmer liegt bei 21 Grad.", de, 0.7, 1},
		{"Morgen wird es regnen, nimm einen Schirm mit.", de, 0.7, 1},
		{"It will rain tomorrow, take an umbrella.", en, 0.7, 1},
		{"The meeting is at 10 am.", en, 0.7, 1},
		{"How are you today?", en, 0.7, 1},
		// German with English words: the guess may be English, but not sure enough.
		{"Das Meeting ist um 10 Uhr.", en, 0, 0.69},
		{"Hast du den Release gemergt?", en, 0, 0.69},
	}
	for _, tt := range tests {
		g, ok := d.Detect(tt.text)
		if !ok {
			t.Errorf("Detect(%q): no guess", tt.text)
			continue
		}
		if g.Confidence < tt.minConf || g.Confidence > tt.maxConf {
			t.Errorf("Detect(%q) confidence = %.2f, want %.2f to %.2f", tt.text, g.Confidence, tt.minConf, tt.maxConf)
		}
		if tt.minConf > 0 && g.Language != tt.want {
			t.Errorf("Detect(%q) = %s, want %s", tt.text, g.Language, tt.want)
		}
	}
	if _, ok := d.Detect("1234 !!"); ok {
		t.Error("Detect on digits gave a guess")
	}
}

func TestNewChecksLanguages(t *testing.T) {
	de, en := lang(t, "de"), lang(t, "en")
	for name, langs := range map[string][]speech.Language{
		"one":        {de},
		"duplicate":  {de, de},
		"unknown":    {de, lang(t, "xx")},
		"zero value": {de, {}},
	} {
		if _, err := New(langs); err == nil {
			t.Errorf("%s: New accepted %v", name, langs)
		}
	}
	if _, err := New([]speech.Language{de, en}); err != nil {
		t.Errorf("de, en: %v", err)
	}
}
