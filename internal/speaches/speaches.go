// Package speaches calls the text-to-speech endpoint of a speaches server
// (OpenAI-compatible POST /v1/audio/speech). It implements speech.Synthesizer and
// always asks for raw PCM at a fixed sample rate, so the pieces can be joined without
// decoding. It never logs the text.
package speaches

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/subpathdev/voice-router/internal/speech"
)

// maxAudio caps one response: 4096 characters at 22050 Hz are about 5 minutes,
// about 13 MB of PCM.
const maxAudio = 64 << 20

// speechRequest is the wire format of speaches' CreateSpeechRequestBody.
type speechRequest struct {
	Model          string  `json:"model"`
	Voice          string  `json:"voice"`
	Input          string  `json:"input"`
	ResponseFormat string  `json:"response_format"`
	SampleRate     int     `json:"sample_rate"`
	Speed          float64 `json:"speed"`
}

type client struct {
	endpoint string
	http     *http.Client
}

// New returns a Synthesizer for the speaches server at baseURL (for example
// http://10.42.0.1:11436). The http.Client sets the timeout and connection reuse.
func New(baseURL string, hc *http.Client) (speech.Synthesizer, error) {
	u, err := url.Parse(baseURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("speaches: base URL %q is not an http(s) URL", baseURL)
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, fmt.Errorf("speaches: base URL %q must not carry credentials, a query or a fragment", baseURL)
	}
	if hc == nil {
		return nil, errors.New("speaches: an http.Client is required")
	}
	return &client{endpoint: strings.TrimRight(u.String(), "/") + "/v1/audio/speech", http: hc}, nil
}

// Synthesize asks speaches for u.Text as PCM at u.Rate.
func (c *client) Synthesize(ctx context.Context, u speech.Utterance) (speech.Audio, error) {
	body, err := json.Marshal(speechRequest{
		Model:          u.Voice.Model(),
		Voice:          u.Voice.Name(),
		Input:          u.Text,
		ResponseFormat: "pcm",
		SampleRate:     u.Rate.Hz(),
		Speed:          u.Speed.Float(),
	})
	if err != nil {
		return speech.Audio{}, fmt.Errorf("%w: encode request: %w", speech.ErrSynthesis, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return speech.Audio{}, fmt.Errorf("%w: %w", speech.ErrSynthesis, err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		// The error names the URL, never the body.
		return speech.Audio{}, fmt.Errorf("%w: %w", speech.ErrSynthesis, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return speech.Audio{}, fmt.Errorf("%w: speaches answered %d for model %s: %s",
			speech.ErrSynthesis, resp.StatusCode, u.Voice.Model(), errorDetail(resp.Body))
	}
	pcm, err := io.ReadAll(io.LimitReader(resp.Body, maxAudio+1))
	if err != nil {
		return speech.Audio{}, fmt.Errorf("%w: read audio: %w", speech.ErrSynthesis, err)
	}
	if len(pcm) > maxAudio {
		return speech.Audio{}, fmt.Errorf("%w: audio larger than %d bytes", speech.ErrSynthesis, maxAudio)
	}
	audio, err := speech.NewAudio(u.Rate, pcm)
	if err != nil {
		return speech.Audio{}, fmt.Errorf("%w: %w", speech.ErrSynthesis, err)
	}
	return audio, nil
}

// errorDetail reads speaches' {"detail": "..."} error, shortened. speaches' details
// name the model, not the input.
func errorDetail(r io.Reader) string {
	raw, _ := io.ReadAll(io.LimitReader(r, 4<<10))
	var e struct {
		Detail any `json:"detail"`
	}
	if json.Unmarshal(raw, &e) == nil {
		if s, ok := e.Detail.(string); ok && s != "" {
			return truncate(s)
		}
	}
	return "(no detail)"
}

func truncate(s string) string {
	const n = 200
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
