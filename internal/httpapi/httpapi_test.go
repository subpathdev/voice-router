package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/subpathdev/voice-router/internal/speech"
)

const secretText = "Mein geheimer Satz. My secret sentence."

type fakeSpeaker struct {
	got speech.Request
	out speech.Speech
	err error
}

func (f *fakeSpeaker) Speak(_ context.Context, req speech.Request) (speech.Speech, error) {
	f.got = req
	return f.out, f.err
}

type fakeWAV struct{}

func (fakeWAV) Encode(a speech.Audio) []byte { return append([]byte("WAV:"), a.PCM()...) }
func (fakeWAV) ContentType() string          { return "audio/wav" }

func audio(t *testing.T) speech.Speech {
	t.Helper()
	rate, _ := speech.ParseSampleRate(8000)
	a, err := speech.NewAudio(rate, []byte{1, 0, 2, 0})
	if err != nil {
		t.Fatal(err)
	}
	de, _ := speech.ParseLanguage("de")
	en, _ := speech.ParseLanguage("en")
	return speech.Speech{Audio: a, Segments: []speech.Segment{{Language: de, Runes: 19}, {Language: en, Runes: 20}}}
}

func newHandler(t *testing.T, sp *fakeSpeaker) (http.Handler, *bytes.Buffer) {
	t.Helper()
	logs := new(bytes.Buffer)
	h, err := New(sp, Options{WAV: fakeWAV{}, Logger: slog.New(slog.NewJSONHandler(logs, nil))})
	if err != nil {
		t.Fatal(err)
	}
	return h, logs
}

func post(t *testing.T, h http.Handler, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/v1/audio/speech", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func body(t *testing.T, fields map[string]any) string {
	t.Helper()
	b, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestCreateSpeech(t *testing.T) {
	tests := []struct {
		name      string
		fields    map[string]any
		wantType  string
		wantBody  string
		wantSpeed float64
	}{
		{"default is wav, as Open WebUI asks", map[string]any{"model": "auto", "input": secretText, "voice": "auto"},
			"audio/wav", "WAV:\x01\x00\x02\x00", 1},
		{"wav", map[string]any{"model": "auto", "input": secretText, "response_format": "wav", "speed": 1.5},
			"audio/wav", "WAV:\x01\x00\x02\x00", 1.5},
		{"pcm", map[string]any{"model": "auto", "input": secretText, "response_format": "pcm"},
			"audio/pcm", "\x01\x00\x02\x00", 1},
		{"unknown fields are fine", map[string]any{"model": "auto", "input": secretText, "instructions": "x"},
			"audio/wav", "WAV:\x01\x00\x02\x00", 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sp := &fakeSpeaker{out: audio(t)}
			h, logs := newHandler(t, sp)
			rec := post(t, h, body(t, tt.fields))
			if rec.Code != http.StatusOK {
				t.Fatalf("status %d: %s", rec.Code, rec.Body)
			}
			if ct := rec.Header().Get("Content-Type"); ct != tt.wantType {
				t.Errorf("Content-Type = %q, want %q", ct, tt.wantType)
			}
			if rec.Body.String() != tt.wantBody {
				t.Errorf("body = %q, want %q", rec.Body, tt.wantBody)
			}
			if sp.got.Text != secretText || sp.got.Speed.Float() != tt.wantSpeed {
				t.Errorf("speaker got %+v", sp.got)
			}
			if !strings.Contains(logs.String(), `"segments":"de,en"`) || !strings.Contains(logs.String(), `"runes":39`) {
				t.Errorf("log line missing segments: %s", logs)
			}
			assertNoText(t, logs.String(), rec.Body.String())
		})
	}
}

func TestCreateSpeechRejects(t *testing.T) {
	tests := []struct {
		name string
		body string
		want string
	}{
		{"model is not auto", body(t, map[string]any{"model": "speaches-ai/piper-de_DE-thorsten-medium", "input": secretText}), "model"},
		{"mp3", body(t, map[string]any{"model": "auto", "input": secretText, "response_format": "mp3"}), "response_format"},
		{"no input", body(t, map[string]any{"model": "auto"}), "input"},
		{"empty input", body(t, map[string]any{"model": "auto", "input": ""}), "input"},
		{"too long", body(t, map[string]any{"model": "auto", "input": strings.Repeat("a", 4097)}), "input"},
		{"speed too fast", body(t, map[string]any{"model": "auto", "input": secretText, "speed": 5}), "speed"},
		{"not JSON", "{", ""},
		{"too large", `{"model":"auto","input":"` + strings.Repeat("a", 70<<10) + `"}`, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sp := &fakeSpeaker{out: audio(t)}
			h, logs := newHandler(t, sp)
			rec := post(t, h, tt.body)
			if rec.Code != http.StatusBadRequest && rec.Code != http.StatusRequestEntityTooLarge {
				t.Fatalf("status %d: %s", rec.Code, rec.Body)
			}
			var e struct {
				Error struct{ Message, Type string }
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil || e.Error.Message == "" {
				t.Fatalf("error body %q: %v", rec.Body, err)
			}
			if !strings.Contains(e.Error.Message, tt.want) {
				t.Errorf("message %q doesn't mention %q", e.Error.Message, tt.want)
			}
			if sp.got.Text != "" {
				t.Error("the speaker was called")
			}
			assertNoText(t, logs.String(), rec.Body.String())
		})
	}
}

func TestCreateSpeechErrors(t *testing.T) {
	tests := []struct {
		name string
		err  error
		code int
		typ  string
	}{
		{"empty after trimming", speech.ErrEmptyInput, http.StatusBadRequest, "invalid_request_error"},
		{"speaches down", fmt.Errorf("segment 1 of 2 (de): %w: connection refused", speech.ErrSynthesis), http.StatusBadGateway, "upstream_error"},
		{"timeout", fmt.Errorf("%w: %w", speech.ErrSynthesis, context.DeadlineExceeded), http.StatusGatewayTimeout, "timeout"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h, logs := newHandler(t, &fakeSpeaker{err: tt.err})
			rec := post(t, h, body(t, map[string]any{"model": "auto", "input": secretText}))
			if rec.Code != tt.code || !strings.Contains(rec.Body.String(), `"type":"`+tt.typ+`"`) {
				t.Errorf("got %d %s, want %d %s", rec.Code, rec.Body, tt.code, tt.typ)
			}
			assertNoText(t, logs.String(), rec.Body.String())
		})
	}
}

func TestHealthAndMetrics(t *testing.T) {
	sp := &fakeSpeaker{out: audio(t)}
	h, _ := newHandler(t, sp)
	post(t, h, body(t, map[string]any{"model": "auto", "input": secretText}))

	for path, want := range map[string]string{
		"/healthz": "ok",
		"/metrics": `voice_router_segments_total{language="en"} 1`,
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		b, _ := io.ReadAll(rec.Body)
		if rec.Code != http.StatusOK || !strings.Contains(string(b), want) {
			t.Errorf("GET %s = %d, want body containing %q:\n%.500s", path, rec.Code, want, b)
		}
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/audio/speech", nil))
	if rec.Code == http.StatusOK {
		t.Error("GET /v1/audio/speech succeeded")
	}
}

func TestNewNeedsParts(t *testing.T) {
	if _, err := New(nil, Options{WAV: fakeWAV{}}); err == nil {
		t.Error("accepted a nil speaker")
	}
	if _, err := New(&fakeSpeaker{}, Options{}); err == nil {
		t.Error("accepted no WAV encoder")
	}
}

// assertNoText checks that no part of the spoken text shows up in logs or error bodies.
func assertNoText(t *testing.T, outputs ...string) {
	t.Helper()
	for _, out := range outputs {
		for _, part := range []string{"geheim", "secret", strings.Repeat("a", 50)} {
			if strings.Contains(out, part) {
				t.Errorf("output contains the text (%q):\n%.300s", part, out)
			}
		}
	}
}
