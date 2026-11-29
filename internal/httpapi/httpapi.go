// Package httpapi serves the API described in api/openapi.yaml: an OpenAI-compatible
// POST /v1/audio/speech, GET /healthz, and Prometheus metrics at /metrics.
//
// The spec is the source of truth: the wire types and the typed server interface are
// generated into package oapi, and every request is validated against the spec before it
// reaches a handler. This package only translates between the wire format and the
// speech domain. It never logs the text.
package httpapi

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	middleware "github.com/oapi-codegen/nethttp-middleware"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	apispec "github.com/subpathdev/voice-router/api"
	"github.com/subpathdev/voice-router/internal/httpapi/oapi"
	"github.com/subpathdev/voice-router/internal/speech"
)

// maxBody is enough for 4096 characters of the widest UTF-8 plus the JSON around them.
const maxBody = 64 << 10

// Speaker is what the handlers need from the domain.
type Speaker interface {
	Speak(ctx context.Context, req speech.Request) (speech.Speech, error)
}

// Encoder writes audio as one file format.
type Encoder interface {
	Encode(a speech.Audio) []byte
	ContentType() string
}

// Options configure the handler. A plain config struct.
type Options struct {
	// WAV encodes response_format "wav". Required.
	WAV Encoder
	// Logger gets one line per request, without the text. nil discards logs.
	Logger *slog.Logger
	// Registry receives the metrics and is served at /metrics. nil: a new registry.
	Registry *prometheus.Registry
}

// New returns the HTTP handler.
func New(svc Speaker, opts Options) (http.Handler, error) {
	if svc == nil || opts.WAV == nil {
		return nil, errors.New("httpapi: a Speaker and a WAV encoder are required")
	}
	log := opts.Logger
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	reg := opts.Registry
	if reg == nil {
		reg = prometheus.NewRegistry()
	}
	m, err := newMetrics(reg)
	if err != nil {
		return nil, err
	}
	spec, err := loadSpec()
	if err != nil {
		return nil, err
	}
	h := &handlers{svc: svc, wav: opts.WAV, log: log, metrics: m}

	validate := middleware.OapiRequestValidatorWithOptions(spec, &middleware.Options{
		DoNotValidateServers: true, // runs behind a gateway under any host name
		ErrorHandlerWithOpts: func(_ context.Context, err error, w http.ResponseWriter, _ *http.Request, o middleware.ErrorHandlerOpts) {
			m.requests.WithLabelValues("invalid").Inc()
			writeError(w, o.StatusCode, "invalid_request_error", validationMessage(err))
		},
	})
	strict := oapi.NewStrictHandlerWithOptions(h, nil, oapi.StrictHTTPServerOptions{
		RequestErrorHandlerFunc: func(w http.ResponseWriter, _ *http.Request, _ error) {
			m.requests.WithLabelValues("invalid").Inc()
			writeError(w, http.StatusBadRequest, "invalid_request_error", "the request body is not valid JSON")
		},
		ResponseErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			log.Error("write response", "path", r.URL.Path, "err", err.Error())
		},
	})
	api := http.NewServeMux()
	oapi.HandlerFromMux(strict, api)

	mux := http.NewServeMux()
	mux.Handle("/v1/", limitBody(validate(api)))
	mux.Handle("GET /healthz", api)
	mux.Handle("GET /metrics", promhttp.HandlerFor(reg, promhttp.HandlerOpts{}))
	return mux, nil
}

func loadSpec() (*openapi3.T, error) {
	spec, err := openapi3.NewLoader().LoadFromData(apispec.YAML)
	if err != nil {
		return nil, fmt.Errorf("load OpenAPI spec: %w", err)
	}
	if err := spec.Validate(context.Background()); err != nil {
		return nil, fmt.Errorf("invalid OpenAPI spec: %w", err)
	}
	return spec, nil
}

// validationMessage keeps the first line of kin-openapi's error. Its later lines can
// quote the offending value, which for "input" is the text.
func validationMessage(err error) string {
	msg, _, _ := strings.Cut(err.Error(), "\n")
	if i := strings.Index(msg, ": Value "); i >= 0 {
		msg = msg[:i]
	}
	return msg
}

func limitBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, maxBody)
		next.ServeHTTP(w, r)
	})
}

// handlers implements oapi.StrictServerInterface on top of the Speaker.
type handlers struct {
	svc     Speaker
	wav     Encoder
	log     *slog.Logger
	metrics *metrics
}

var _ oapi.StrictServerInterface = (*handlers)(nil)

func (h *handlers) GetHealth(context.Context, oapi.GetHealthRequestObject) (oapi.GetHealthResponseObject, error) {
	return oapi.GetHealth200TextResponse("ok\n"), nil
}

func (h *handlers) CreateSpeech(ctx context.Context, req oapi.CreateSpeechRequestObject) (oapi.CreateSpeechResponseObject, error) {
	start := time.Now()
	in, format, err := toRequest(req.Body)
	if err != nil {
		h.metrics.requests.WithLabelValues("invalid").Inc()
		return oapi.CreateSpeech400JSONResponse{ErrorJSONResponse: errorBody("invalid_request_error", err.Error())}, nil
	}
	out, err := h.svc.Speak(ctx, in)
	elapsed := time.Since(start)
	if err != nil {
		return h.speakError(ctx, err, elapsed), nil
	}

	langs := make([]string, len(out.Segments))
	for i, s := range out.Segments {
		langs[i] = s.Language.String()
		h.metrics.segments.WithLabelValues(langs[i]).Inc()
	}
	h.metrics.requests.WithLabelValues("ok").Inc()
	h.metrics.duration.Observe(elapsed.Seconds())
	h.metrics.audio.Add(out.Audio.Duration().Seconds())
	h.log.Info("speech",
		"segments", strings.Join(langs, ","),
		"runes", totalRunes(out.Segments),
		"audio_ms", out.Audio.Duration().Milliseconds(),
		"took_ms", elapsed.Milliseconds(),
		"format", format,
	)

	if format == oapi.Pcm {
		pcm := out.Audio.PCM()
		return oapi.CreateSpeech200AudiopcmResponse{Body: bytes.NewReader(pcm), ContentLength: int64(len(pcm))}, nil
	}
	file := h.wav.Encode(out.Audio)
	return oapi.CreateSpeech200AudiowavResponse{Body: bytes.NewReader(file), ContentLength: int64(len(file))}, nil
}

// toRequest maps the wire request to the domain's. The spec has already checked the
// ranges; the domain checks them again.
func toRequest(b *oapi.CreateSpeechRequest) (speech.Request, oapi.CreateSpeechRequestResponseFormat, error) {
	if b == nil {
		return speech.Request{}, "", errors.New("missing request body")
	}
	format := oapi.Wav
	if b.ResponseFormat != nil {
		format = *b.ResponseFormat
	}
	speed := speech.NormalSpeed()
	if b.Speed != nil {
		s, err := speech.ParseSpeed(float64(*b.Speed))
		if err != nil {
			return speech.Request{}, "", err
		}
		speed = s
	}
	return speech.Request{Text: b.Input, Speed: speed}, format, nil
}

func (h *handlers) speakError(ctx context.Context, err error, elapsed time.Duration) oapi.CreateSpeechResponseObject {
	switch {
	case errors.Is(err, speech.ErrEmptyInput), errors.Is(err, speech.ErrInputTooLong), errors.Is(err, speech.ErrInvalidSpeed):
		h.metrics.requests.WithLabelValues("invalid").Inc()
		return oapi.CreateSpeech400JSONResponse{ErrorJSONResponse: errorBody("invalid_request_error", err.Error())}
	case errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil:
		h.metrics.requests.WithLabelValues("timeout").Inc()
		h.log.Warn("speech timed out", "took_ms", elapsed.Milliseconds(), "err", err.Error())
		return oapi.CreateSpeech504JSONResponse(errorBody("timeout", "speech synthesis timed out"))
	default:
		h.metrics.requests.WithLabelValues("upstream_error").Inc()
		h.log.Error("speech failed", "took_ms", elapsed.Milliseconds(), "err", err.Error())
		return oapi.CreateSpeech502JSONResponse(errorBody("upstream_error", err.Error()))
	}
}

func totalRunes(segs []speech.Segment) int {
	n := 0
	for _, s := range segs {
		n += s.Runes
	}
	return n
}

func errorBody(typ, msg string) oapi.ErrorJSONResponse {
	var e oapi.ErrorJSONResponse
	e.Error.Type = typ
	e.Error.Message = msg
	return e
}

func writeError(w http.ResponseWriter, status int, typ, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = fmt.Fprintf(w, `{"error":{"message":%q,"type":%q}}`+"\n", msg, typ)
}
