package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestEndToEnd runs the whole service (real detector, real WAV encoder, real HTTP)
// against a fake speaches that returns one sample per input character, and checks that
// a mixed German and English text is spoken by both voices in order, as one WAV file,
// and that the text never reaches the log.
func TestEndToEnd(t *testing.T) {
	var mu sync.Mutex
	var models []string
	speaches := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var full map[string]any
		_ = json.NewDecoder(r.Body).Decode(&full)
		if full["response_format"] != "pcm" || full["sample_rate"] != float64(22050) {
			http.Error(w, "want pcm at 22050", http.StatusBadRequest)
			return
		}
		mu.Lock()
		models = append(models, full["model"].(string))
		mu.Unlock()
		_, _ = w.Write(make([]byte, 2*len([]rune(full["input"].(string)))))
	}))
	defer speaches.Close()

	logs := new(syncBuffer)
	a, err := newApp(func(k string) string {
		return map[string]string{"SPEACHES_URL": speaches.URL, "LISTEN_ADDR": "127.0.0.1:0"}[k]
	}, logs)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- a.serveOn(ctx, ln) }()

	german := "Ich habe den Pod neu gestartet."
	english := "It will rain tomorrow, take an umbrella."
	body := `{"model":"auto","voice":"auto","input":"` + german + " " + english + `","response_format":"wav"}`
	resp, err := http.Post("http://"+ln.Addr().String()+"/v1/audio/speech", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	file, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "audio/wav" {
		t.Fatalf("status %d %s: %s", resp.StatusCode, resp.Header.Get("Content-Type"), file)
	}

	wantModels := []string{"speaches-ai/piper-de_DE-thorsten-medium", "speaches-ai/piper-en_US-ryan-high"}
	if strings.Join(models, " ") != strings.Join(wantModels, " ") {
		t.Errorf("speaches got models %v, want %v", models, wantModels)
	}
	// Samples: one per character of each part, plus a 150 ms pause at 22050 Hz.
	wantSamples := len(german) + len(english) + 3307
	if len(file) < 44 || string(file[:4]) != "RIFF" || string(file[8:12]) != "WAVE" {
		t.Fatalf("not a WAV file: % x", file[:min(len(file), 44)])
	}
	if got := binary.LittleEndian.Uint32(file[40:44]); int(got) != 2*wantSamples || len(file) != 44+2*wantSamples {
		t.Errorf("data size %d (file %d), want %d", got, len(file), 2*wantSamples)
	}
	if rate := binary.LittleEndian.Uint32(file[24:28]); rate != 22050 {
		t.Errorf("sample rate %d", rate)
	}

	resp, err = http.Get("http://" + ln.Addr().String() + "/metrics")
	if err != nil {
		t.Fatal(err)
	}
	metrics, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	for _, want := range []string{`voice_router_segments_total{language="de"} 1`, `voice_router_segments_total{language="en"} 1`, `voice_router_requests_total{result="ok"} 1`} {
		if !strings.Contains(string(metrics), want) {
			t.Errorf("/metrics lacks %q", want)
		}
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("serve: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("server didn't shut down")
	}
	out := logs.String()
	if !strings.Contains(out, `"segments":"de,en"`) {
		t.Errorf("log has no speech line:\n%s", out)
	}
	for _, part := range []string{"Pod", "umbrella"} {
		if strings.Contains(out, part) {
			t.Errorf("log contains the text (%q):\n%s", part, out)
		}
	}
}

func TestConfigErrorStopsStart(t *testing.T) {
	if _, err := newApp(func(string) string { return "" }, io.Discard); err == nil || !strings.Contains(err.Error(), "SPEACHES_URL") {
		t.Errorf("err = %v", err)
	}
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}
