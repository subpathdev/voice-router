// Package httpapi serves the API described in api/openapi.yaml: an OpenAI-compatible
// POST /v1/audio/speech and GET /healthz, plus a metrics handler at /metrics if given.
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

	apispec "github.com/subpathdev/voice-router/api"
	"github.com/subpathdev/voice-router/internal/httpapi/oapi"
	"github.com/subpathdev/voice-router/internal/speech"
)

// maxBody is enough for 4096 characters of the widest UTF-8 plus the JSON around them.
const maxBody = 64 << 10

// Speaker is what the handlers need from the domain.
type Speaker interface {
	Speak(ctx context.Context, text speech.Text, speed speech.Speed) (speech.Speech, error)
}

// Encoder writes audio as one file format.
type Encoder interface {
	Encode(a speech.Audio) []byte
	ContentType() string
}

// Recorder counts what the handlers do. It never gets the text.
type Recorder interface {
	Spoken(s speech.Speech, took time.Duration)
	Rejected()
	TimedOut()
	Failed()
}

// Option changes an optional part of the handler.
type Option func(*handlers)

// WithLogger logs one line per request, without the text. Default: no logs.
func WithLogger(l *slog.Logger) Option {
	return func(h *handlers) {
		if l != nil {
			h.log = l
		}
	}
}

// WithRecorder counts requests. Default: nothing is counted.
func WithRecorder(r Recorder) Option {
	return func(h *handlers) {
		if r != nil {
			h.rec = r
		}
	}
}

// WithMetrics serves m at GET /metrics. Default: no /metrics.
func WithMetrics(m http.Handler) Option {
	return func(h *handlers) { h.metrics = m }
}

// New returns the HTTP handler. svc speaks, wav writes response_format "wav".
func New(svc Speaker, wav Encoder, opts ...Option) (http.Handler, error) {
	if svc == nil || wav == nil {
		return nil, errors.New("httpapi: a Speaker and a WAV encoder are required")
	}
	h := &handlers{svc: svc, wav: wav, log: slog.New(slog.DiscardHandler), rec: noRecorder{}}
	for _, o := range opts {
		o(h)
	}
	spec, err := loadSpec()
	if err != nil {
		return nil, err
	}

	validate := middleware.OapiRequestValidatorWithOptions(spec, &middleware.Options{
		DoNotValidateServers: true, // runs behind a gateway under any host name
		ErrorHandlerWithOpts: func(_ context.Context, err error, w http.ResponseWriter, _ *http.Request, o middleware.ErrorHandlerOpts) {
			h.rec.Rejected()
			writeError(w, o.StatusCode, "invalid_request_error", validationMessage(err))
		},
	})
	strict := oapi.NewStrictHandlerWithOptions(h, nil, oapi.StrictHTTPServerOptions{
		RequestErrorHandlerFunc: func(w http.ResponseWriter, _ *http.Request, _ error) {
			h.rec.Rejected()
			writeError(w, http.StatusBadRequest, "invalid_request_error", "the request body is not valid JSON")
		},
		ResponseErrorHandlerFunc: func(_ http.ResponseWriter, r *http.Request, err error) {
			h.log.Error("write response", "path", r.URL.Path, "err", err.Error())
		},
	})
	api := http.NewServeMux()
	oapi.HandlerFromMux(strict, api)

	mux := http.NewServeMux()
	mux.Handle("/v1/", limitBody(validate(api)))
	mux.Handle("GET /healthz", api)
	if h.metrics != nil {
		mux.Handle("GET /metrics", h.metrics)
	}
	return mux, nil
}

// noRecorder is the default Recorder: it counts nothing.
type noRecorder struct{}

func (noRecorder) Spoken(speech.Speech, time.Duration) {}
func (noRecorder) Rejected()                           {}
func (noRecorder) TimedOut()                           {}
func (noRecorder) Failed()                             {}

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
	rec     Recorder
	metrics http.Handler
}

var _ oapi.StrictServerInterface = (*handlers)(nil)

func (h *handlers) GetHealth(context.Context, oapi.GetHealthRequestObject) (oapi.GetHealthResponseObject, error) {
	return oapi.GetHealth200TextResponse("ok\n"), nil
}

func (h *handlers) CreateSpeech(ctx context.Context, req oapi.CreateSpeechRequestObject) (oapi.CreateSpeechResponseObject, error) {
	start := time.Now()
	text, speed, format, err := fromWire(req.Body)
	if err != nil {
		h.rec.Rejected()
		return oapi.CreateSpeech400JSONResponse{ErrorJSONResponse: errorBody("invalid_request_error", err.Error())}, nil
	}
	out, err := h.svc.Speak(ctx, text, speed)
	elapsed := time.Since(start)
	if err != nil {
		return h.speakError(ctx, err, elapsed), nil
	}

	langs := make([]string, len(out.Segments))
	for i, s := range out.Segments {
		langs[i] = s.Language.String()
	}
	h.rec.Spoken(out, elapsed)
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

// fromWire maps the wire request to the domain's values. The spec has already checked
// the ranges; the values check them again (and that the text isn't only spaces).
func fromWire(b *oapi.CreateSpeechRequest) (speech.Text, speech.Speed, oapi.CreateSpeechRequestResponseFormat, error) {
	if b == nil {
		return speech.Text{}, speech.Speed{}, "", errors.New("missing request body")
	}
	text, err := speech.ParseText(b.Input)
	if err != nil {
		return speech.Text{}, speech.Speed{}, "", err
	}
	speed := speech.NormalSpeed()
	if b.Speed != nil {
		if speed, err = speech.ParseSpeed(float64(*b.Speed)); err != nil {
			return speech.Text{}, speech.Speed{}, "", err
		}
	}
	format := oapi.Wav
	if b.ResponseFormat != nil {
		format = *b.ResponseFormat
	}
	return text, speed, format, nil
}

func (h *handlers) speakError(ctx context.Context, err error, elapsed time.Duration) oapi.CreateSpeechResponseObject {
	switch {
	case errors.Is(err, speech.ErrEmptyText), errors.Is(err, speech.ErrTextTooLong), errors.Is(err, speech.ErrInvalidSpeed):
		h.rec.Rejected()
		return oapi.CreateSpeech400JSONResponse{ErrorJSONResponse: errorBody("invalid_request_error", err.Error())}
	case errors.Is(err, context.DeadlineExceeded) || ctx.Err() != nil:
		h.rec.TimedOut()
		h.log.Warn("speech timed out", "took_ms", elapsed.Milliseconds(), "err", err.Error())
		return oapi.CreateSpeech504JSONResponse(errorBody("timeout", "speech synthesis timed out"))
	default:
		h.rec.Failed()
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
