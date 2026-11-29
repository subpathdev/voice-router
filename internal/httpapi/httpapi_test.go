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
	"time"

	"github.com/subpathdev/voice-router/internal/speech"
)

const secretText = "Mein geheimer Satz. My secret sentence."

type fakeSpeaker struct {
	called bool
	text   speech.Text
	speed  speech.Speed
	out    speech.Speech
	err    error
}

func (f *fakeSpeaker) Speak(_ context.Context, text speech.Text, speed speech.Speed) (speech.Speech, error) {
	f.called, f.text, f.speed = true, text, speed
	return f.out, f.err
}

// fakeRecorder counts the calls, by name.
type fakeRecorder struct {
	calls  []string
	spoken speech.Speech
}

func (f *fakeRecorder) Spoken(s speech.Speech, _ time.Duration) {
	f.calls = append(f.calls, "spoken")
	f.spoken = s
}
func (f *fakeRecorder) Rejected() { f.calls = append(f.calls, "rejected") }
func (f *fakeRecorder) TimedOut() { f.calls = append(f.calls, "timeout") }
func (f *fakeRecorder) Failed()   { f.calls = append(f.calls, "failed") }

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

func newHandler(t *testing.T, sp *fakeSpeaker) (http.Handler, *bytes.Buffer, *fakeRecorder) {
	t.Helper()
	logs := new(bytes.Buffer)
	rec := &fakeRecorder{}
	metrics := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "metrics here") })
	h, err := New(sp, fakeWAV{},
		WithLogger(slog.New(slog.NewJSONHandler(logs, nil))),
		WithRecorder(rec),
		WithMetrics(metrics),
	)
	if err != nil {
		t.Fatal(err)
	}
	return h, logs, rec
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
			h, logs, recorder := newHandler(t, sp)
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
			if want, _ := speech.ParseText(secretText); sp.text != want || sp.speed.Float() != tt.wantSpeed {
				t.Errorf("speaker got %v at %v", sp.text, sp.speed.Float())
			}
			if !strings.Contains(logs.String(), `"segments":"de,en"`) || !strings.Contains(logs.String(), `"runes":39`) {
				t.Errorf("log line missing segments: %s", logs)
			}
			if strings.Join(recorder.calls, ",") != "spoken" || len(recorder.spoken.Segments) != 2 {
				t.Errorf("recorder got %v, %v", recorder.calls, recorder.spoken.Segments)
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
		{"only spaces", body(t, map[string]any{"model": "auto", "input": "   "}), "input is empty"},
		{"too long", body(t, map[string]any{"model": "auto", "input": strings.Repeat("a", 4097)}), "input"},
		{"speed too fast", body(t, map[string]any{"model": "auto", "input": secretText, "speed": 5}), "speed"},
		{"not JSON", "{", ""},
		{"too large", `{"model":"auto","input":"` + strings.Repeat("a", 70<<10) + `"}`, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sp := &fakeSpeaker{out: audio(t)}
			h, logs, recorder := newHandler(t, sp)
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
			if sp.called {
				t.Error("the speaker was called")
			}
			if strings.Join(recorder.calls, ",") != "rejected" {
				t.Errorf("recorder got %v, want rejected", recorder.calls)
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
		call string
	}{
		{"nothing to speak", speech.ErrEmptyText, http.StatusBadRequest, "invalid_request_error", "rejected"},
		{"speaches down", fmt.Errorf("segment 1 of 2 (de): %w: connection refused", speech.ErrSynthesis), http.StatusBadGateway, "upstream_error", "failed"},
		{"timeout", fmt.Errorf("%w: %w", speech.ErrSynthesis, context.DeadlineExceeded), http.StatusGatewayTimeout, "timeout", "timeout"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h, logs, recorder := newHandler(t, &fakeSpeaker{err: tt.err})
			rec := post(t, h, body(t, map[string]any{"model": "auto", "input": secretText}))
			if rec.Code != tt.code || !strings.Contains(rec.Body.String(), `"type":"`+tt.typ+`"`) {
				t.Errorf("got %d %s, want %d %s", rec.Code, rec.Body, tt.code, tt.typ)
			}
			if strings.Join(recorder.calls, ",") != tt.call {
				t.Errorf("recorder got %v, want %s", recorder.calls, tt.call)
			}
			assertNoText(t, logs.String(), rec.Body.String())
		})
	}
}

func TestHealthAndMetrics(t *testing.T) {
	sp := &fakeSpeaker{out: audio(t)}
	h, _, _ := newHandler(t, sp)

	for path, want := range map[string]string{
		"/healthz": "ok",
		"/metrics": "metrics here",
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
	if _, err := New(nil, fakeWAV{}); err == nil {
		t.Error("accepted a nil speaker")
	}
	if _, err := New(&fakeSpeaker{}, nil); err == nil {
		t.Error("accepted no WAV encoder")
	}
}

// Without options: no logs, nothing counted, no /metrics, and speech still works.
func TestDefaults(t *testing.T) {
	h, err := New(&fakeSpeaker{out: audio(t)}, fakeWAV{})
	if err != nil {
		t.Fatal(err)
	}
	if rec := post(t, h, body(t, map[string]any{"model": "auto", "input": secretText})); rec.Code != http.StatusOK {
		t.Errorf("speech: %d", rec.Code)
	}
	if rec := post(t, h, "{"); rec.Code != http.StatusBadRequest {
		t.Errorf("bad JSON: %d", rec.Code)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if rec.Code != http.StatusNotFound {
		t.Errorf("GET /metrics = %d, want 404", rec.Code)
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
