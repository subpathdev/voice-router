package config

import (
	"strings"
	"testing"
	"time"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestLoadDefaults(t *testing.T) {
	c, err := Load(env(map[string]string{"SPEACHES_URL": "http://10.42.0.1:11436"}))
	if err != nil {
		t.Fatal(err)
	}
	if c.Addr != ":8080" || c.SpeachesURL != "http://10.42.0.1:11436" || c.Timeout != 170*time.Second {
		t.Errorf("config = %+v", c)
	}
	s := c.Speech
	if s.Fallback.String() != "de" || s.MinConfidence != 0.7 || s.MinWords != 3 || s.Rate.Hz() != 22050 || s.Pause != 150*time.Millisecond {
		t.Errorf("speech settings = %+v", s)
	}
	if len(c.Languages) != 2 || c.Languages[0].String() != "de" || c.Languages[1].String() != "en" {
		t.Errorf("languages = %v", c.Languages)
	}
	if v := s.Voices[c.Languages[1]]; v.String() != "speaches-ai/piper-en_US-ryan-high:ryan" {
		t.Errorf("English voice = %v", v)
	}
	if v := s.Voices[c.Languages[0]]; v.String() != "speaches-ai/piper-de_DE-thorsten-medium:thorsten" {
		t.Errorf("German voice = %v", v)
	}
}

func TestLoadOverrides(t *testing.T) {
	c, err := Load(env(map[string]string{
		"LISTEN_ADDR":       "127.0.0.1:9000",
		"SPEACHES_URL":      "https://speaches.example",
		"VOICES":            "en=m-en:a, de=m-de:b",
		"FALLBACK_LANGUAGE": "en",
		"MIN_CONFIDENCE":    "0.85",
		"MIN_WORDS":         "0",
		"SAMPLE_RATE":       "24000",
		"PAUSE":             "0s",
		"SPEACHES_TIMEOUT":  "1m",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if c.Addr != "127.0.0.1:9000" || c.Speech.Fallback.String() != "en" || c.Speech.MinConfidence != 0.85 ||
		c.Speech.MinWords != 0 || c.Speech.Rate.Hz() != 24000 || c.Speech.Pause != 0 || c.Timeout != time.Minute {
		t.Errorf("config = %+v", c)
	}
	if c.Languages[0].String() != "en" {
		t.Errorf("fallback not first: %v", c.Languages)
	}
}

func TestLoadErrors(t *testing.T) {
	base := map[string]string{"SPEACHES_URL": "http://10.42.0.1:11436"}
	tests := []struct {
		key, value, want string
	}{
		{"SPEACHES_URL", "", "SPEACHES_URL"},
		{"SPEACHES_URL", "10.42.0.1:11436", "SPEACHES_URL"},
		{"VOICES", "de=m:v", "at least two"},
		{"VOICES", "de=m:v,de=n:w", "twice"},
		{"VOICES", "de=m,en=n:w", "model:voice"},
		{"VOICES", "deu=m:v,en=n:w", "ISO 639-1"},
		{"VOICES", "de:m:v,en=n:w", "lang=model:voice"},
		{"FALLBACK_LANGUAGE", "fr", "no voice"},
		{"FALLBACK_LANGUAGE", "French", "FALLBACK_LANGUAGE"},
		{"MIN_CONFIDENCE", "1.5", "MIN_CONFIDENCE"},
		{"MIN_CONFIDENCE", "high", "MIN_CONFIDENCE"},
		{"MIN_WORDS", "-1", "MIN_WORDS"},
		{"SAMPLE_RATE", "96000", "SAMPLE_RATE"},
		{"PAUSE", "5s", "PAUSE"},
		{"PAUSE", "150", "PAUSE"},
		{"SPEACHES_TIMEOUT", "0s", "SPEACHES_TIMEOUT"},
	}
	for _, tt := range tests {
		t.Run(tt.key+"="+tt.value, func(t *testing.T) {
			m := map[string]string{}
			for k, v := range base {
				m[k] = v
			}
			m[tt.key] = tt.value
			_, err := Load(env(m))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("err = %v, want it to mention %q", err, tt.want)
			}
		})
	}
}
