package httpapi

import (
	"fmt"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
)

type metrics struct {
	requests *prometheus.CounterVec
	segments *prometheus.CounterVec
	duration prometheus.Histogram
	audio    prometheus.Counter
}

func newMetrics(reg *prometheus.Registry) (*metrics, error) {
	m := &metrics{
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
		if err := reg.Register(c); err != nil {
			return nil, fmt.Errorf("register metrics: %w", err)
		}
	}
	for _, r := range []string{"ok", "invalid", "timeout", "upstream_error"} {
		m.requests.WithLabelValues(r)
	}
	return m, nil
}
