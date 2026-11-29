package speaches

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/subpathdev/voice-router/internal/speech"
)

func utterance(t *testing.T) speech.Utterance {
	t.Helper()
	v, _ := speech.ParseVoice("speaches-ai/piper-en_US-ryan-high:ryan")
	r, _ := speech.ParseSampleRate(22050)
	s, _ := speech.ParseSpeed(1.25)
	return speech.Utterance{Voice: v, Text: "Hello there.", Rate: r, Speed: s}
}

func TestSynthesize(t *testing.T) {
	var got speechRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/audio/speech" {
			http.Error(w, "wrong endpoint", http.StatusNotFound)
			return
		}
		if ct := r.Header.Get("Content-Type"); ct != "application/json" {
			http.Error(w, "content type "+ct, http.StatusUnsupportedMediaType)
			return
		}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "audio/pcm")
		_, _ = w.Write([]byte{1, 0, 2, 0})
	}))
	defer srv.Close()

	c, err := New(srv.URL+"/", srv.Client())
	if err != nil {
		t.Fatal(err)
	}
	u := utterance(t)
	a, err := c.Synthesize(context.Background(), u)
	if err != nil {
		t.Fatal(err)
	}
	want := speechRequest{
		Model: "speaches-ai/piper-en_US-ryan-high", Voice: "ryan", Input: "Hello there.",
		ResponseFormat: "pcm", SampleRate: 22050, Speed: 1.25,
	}
	if got != want {
		t.Errorf("request = %+v\nwant %+v", got, want)
	}
	if string(a.PCM()) != "\x01\x00\x02\x00" || a.Rate() != u.Rate {
		t.Errorf("audio = %q at %v", a.PCM(), a.Rate())
	}
}

func TestSynthesizeErrors(t *testing.T) {
	tests := []struct {
		name    string
		handler http.HandlerFunc
		wantMsg string
	}{
		{"model missing", func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"detail":"Model 'x' is not installed locally."}`))
		}, "404 for model speaches-ai/piper-en_US-ryan-high: Model 'x' is not installed locally."},
		{"no JSON detail", func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "bad gateway", http.StatusBadGateway)
		}, "502 for model speaches-ai/piper-en_US-ryan-high: (no detail)"},
		{"odd byte count", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte{1, 2, 3})
		}, "whole number of 16-bit samples"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(tt.handler)
			defer srv.Close()
			c, _ := New(srv.URL, srv.Client())
			_, err := c.Synthesize(context.Background(), utterance(t))
			if !errors.Is(err, speech.ErrSynthesis) || !strings.Contains(err.Error(), tt.wantMsg) {
				t.Errorf("err = %v, want ErrSynthesis containing %q", err, tt.wantMsg)
			}
			if strings.Contains(err.Error(), "Hello there") {
				t.Errorf("error quotes the text: %v", err)
			}
		})
	}
}

func TestSynthesizeTimeout(t *testing.T) {
	// The handler holds the request until the test ends: an unread request body keeps
	// the server from noticing that the client gave up.
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(release)
	c, _ := New(srv.URL, srv.Client())
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err := c.Synthesize(ctx, utterance(t))
	if !errors.Is(err, context.DeadlineExceeded) || !errors.Is(err, speech.ErrSynthesis) {
		t.Errorf("err = %v, want DeadlineExceeded and ErrSynthesis", err)
	}
}

func TestNewChecksURL(t *testing.T) {
	for _, u := range []string{"", "10.42.0.1:11436", "ftp://x", "http://", "http://u:p@x", "http://x?q=1", "http://x#f"} {
		if _, err := New(u, http.DefaultClient); err == nil {
			t.Errorf("New(%q) accepted", u)
		}
	}
	if _, err := New("http://10.42.0.1:11436", nil); err == nil {
		t.Error("New accepted a nil client")
	}
}
