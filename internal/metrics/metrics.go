// Package metrics records what the voice router does as Prometheus metrics and serves
// them. It records counts, languages and durations, never text.
package metrics

import (
	"fmt"
	"net/http"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/subpathdev/voice-router/internal/speech"
)

// Metrics records request outcomes and serves them in the Prometheus text format.
type Metrics interface {
	// Spoken records a request that returned audio, and how long it took.
	Spoken(s speech.Speech, took time.Duration)
	// Rejected records a request refused as invalid (400).
	Rejected()
	// TimedOut records a request that ran out of time (504).
	TimedOut()
	// Failed records a request where speech synthesis failed (502).
	Failed()
	// Handler serves the metrics, for /metrics.
	Handler() http.Handler
}

// Results are the values of the result label.
const (
	resultOK       = "ok"
	resultInvalid  = "invalid"
	resultTimeout  = "timeout"
	resultUpstream = "upstream_error"
)

type prom struct {
	reg      *prometheus.Registry
	requests *prometheus.CounterVec
	segments *prometheus.CounterVec
	duration prometheus.Histogram
	audio    prometheus.Counter
}

// New returns Metrics on a registry of its own, with the Go and process collectors.
func New() (Metrics, error) {
	m := &prom{
		reg: prometheus.NewRegistry(),
		requests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "voice_router_requests_total",
			Help: "Speech requests by result: ok, invalid, timeout, upstream_error.",
		}, []string{"result"}),
		segments: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "voice_router_segments_total",
			Help: "Runs of one language sent to speaches, by language.",
		}, []string{"language"}),
		duration: prometheus.NewHistogram(prometheus.HistogramOpts{
			Name:    "voice_router_request_duration_seconds",
			Help:    "Time to speak a successful request, including waking the speaches host.",
			Buckets: []float64{0.1, 0.25, 0.5, 1, 2, 4, 8, 16, 32, 64, 128},
		}),
		audio: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "voice_router_audio_seconds_total",
			Help: "Seconds of audio returned.",
		}),
	}
	for _, c := range []prometheus.Collector{
		m.requests, m.segments, m.duration, m.audio,
		collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
	} {
		if err := m.reg.Register(c); err != nil {
			return nil, fmt.Errorf("metrics: register: %w", err)
		}
	}
	// Every result shows up as 0 from the start, so rate() and alerts see the series.
	for _, r := range []string{resultOK, resultInvalid, resultTimeout, resultUpstream} {
		m.requests.WithLabelValues(r)
	}
	return m, nil
}

func (m *prom) Spoken(s speech.Speech, took time.Duration) {
	m.requests.WithLabelValues(resultOK).Inc()
	for _, seg := range s.Segments {
		m.segments.WithLabelValues(seg.Language.String()).Inc()
	}
	m.duration.Observe(took.Seconds())
	m.audio.Add(s.Audio.Duration().Seconds())
}

func (m *prom) Rejected() { m.requests.WithLabelValues(resultInvalid).Inc() }
func (m *prom) TimedOut() { m.requests.WithLabelValues(resultTimeout).Inc() }
func (m *prom) Failed()   { m.requests.WithLabelValues(resultUpstream).Inc() }

func (m *prom) Handler() http.Handler { return promhttp.HandlerFor(m.reg, promhttp.HandlerOpts{}) }
