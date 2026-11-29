package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/subpathdev/voice-router/internal/config"
	"github.com/subpathdev/voice-router/internal/httpapi"
	"github.com/subpathdev/voice-router/internal/lingua"
	"github.com/subpathdev/voice-router/internal/metrics"
	"github.com/subpathdev/voice-router/internal/speaches"
	"github.com/subpathdev/voice-router/internal/speech"
	"github.com/subpathdev/voice-router/internal/wav"
)

// app holds the wired-up parts. Each command is a method on it.
type app struct {
	cfg     config.Config
	svc     speech.Service
	wav     wav.Encoder
	metrics metrics.Metrics
	log     *slog.Logger
}

func run(ctx context.Context, getenv func(string) string, stderr io.Writer) error {
	a, err := newApp(getenv, stderr)
	if err != nil {
		return err
	}
	return a.serve(ctx)
}

func newApp(getenv func(string) string, stderr io.Writer) (*app, error) {
	cfg, err := config.Load(getenv)
	if err != nil {
		return nil, err
	}
	detector, err := lingua.New(cfg.Languages)
	if err != nil {
		return nil, err
	}
	synth, err := speaches.New(cfg.SpeachesURL, &http.Client{
		Timeout: cfg.Timeout,
		Transport: &http.Transport{
			Proxy:       nil, // speaches is on the LAN; never use a proxy from the environment
			DialContext: (&net.Dialer{Timeout: cfg.Timeout, KeepAlive: 30 * time.Second}).DialContext,
			// Short: an open idle connection to speaches' host counts as busy there and
			// would keep it from powering off.
			IdleConnTimeout:     30 * time.Second,
			MaxIdleConnsPerHost: 2,
		},
	})
	if err != nil {
		return nil, err
	}
	svc, err := speech.NewService(detector, synth, cfg.Voices, cfg.Fallback, cfg.Rate,
		speech.WithMinConfidence(cfg.MinConfidence),
		speech.WithMinWords(cfg.MinWords),
		speech.WithPause(cfg.Pause),
	)
	if err != nil {
		return nil, err
	}
	m, err := metrics.New()
	if err != nil {
		return nil, err
	}
	return &app{
		cfg:     cfg,
		svc:     svc,
		wav:     wav.New(),
		metrics: m,
		log:     slog.New(slog.NewJSONHandler(stderr, nil)),
	}, nil
}

// serve runs the HTTP API until ctx is cancelled, then shuts it down gracefully.
func (a *app) serve(ctx context.Context) error {
	ln, err := net.Listen("tcp", a.cfg.Addr)
	if err != nil {
		return err
	}
	return a.serveOn(ctx, ln)
}

func (a *app) serveOn(ctx context.Context, ln net.Listener) error {
	handler, err := httpapi.New(a.svc, a.wav,
		httpapi.WithLogger(a.log),
		httpapi.WithRecorder(a.metrics),
		httpapi.WithMetrics(a.metrics.Handler()),
	)
	if err != nil {
		return err
	}
	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		// Long enough to wake speaches' host and speak a long text.
		WriteTimeout: a.cfg.Timeout + 10*time.Second,
		IdleTimeout:  60 * time.Second,
	}
	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()
	langs := make([]string, len(a.cfg.Languages))
	for i, l := range a.cfg.Languages {
		langs[i] = l.String() + "=" + a.cfg.Voices[l].String()
	}
	a.log.Info("listening", "addr", ln.Addr().String(), "version", version, "voices", fmt.Sprint(langs),
		"fallback", a.cfg.Fallback.String())

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return err
	}
	if err := <-errc; !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
