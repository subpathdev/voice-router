package metrics

import (
	"io"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/subpathdev/voice-router/internal/speech"
)

func TestRecordAndServe(t *testing.T) {
	m, err := New()
	if err != nil {
		t.Fatal(err)
	}
	rate, _ := speech.ParseSampleRate(8000)
	audio, _ := speech.NewAudio(rate, make([]byte, 8000)) // 0.5 s
	de, _ := speech.ParseLanguage("de")
	en, _ := speech.ParseLanguage("en")
	s := speech.Speech{Audio: audio, Segments: []speech.Segment{{Language: de, Runes: 5}, {Language: en, Runes: 7}, {Language: de, Runes: 3}}}

	m.Spoken(s, 300*time.Millisecond)
	m.Rejected()
	m.Rejected()
	m.TimedOut()

	rec := httptest.NewRecorder()
	m.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	body, _ := io.ReadAll(rec.Body)
	for _, want := range []string{
		`voice_router_requests_total{result="ok"} 1`,
		`voice_router_requests_total{result="invalid"} 2`,
		`voice_router_requests_total{result="timeout"} 1`,
		`voice_router_requests_total{result="upstream_error"} 0`,
		`voice_router_segments_total{language="de"} 2`,
		`voice_router_segments_total{language="en"} 1`,
		`voice_router_request_duration_seconds_bucket{le="0.5"} 1`,
		`voice_router_request_duration_seconds_count 1`,
		`voice_router_audio_seconds_total 0.5`,
		`go_goroutines`,
	} {
		if !strings.Contains(string(body), want) {
			t.Errorf("metrics lack %q", want)
		}
	}
}

func TestNewIsIndependent(t *testing.T) {
	// Each Metrics has its own registry, so two in one process don't collide.
	if _, err := New(); err != nil {
		t.Fatal(err)
	}
	if _, err := New(); err != nil {
		t.Fatalf("second New: %v", err)
	}
}
