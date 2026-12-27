# Running it

## Configuration

Environment variables; the table is under **Configuration** in the [README](https://github.com/subpathdev/voice-router/blob/main/README.md). Only `SPEACHES_URL` is required.

## Login

The API has **no authentication of its own**. Put a gateway with authentication in front.

## Health and metrics

`GET /healthz` doesn't call speaches, so a probe never wakes its host. `GET /metrics` has `voice_router_requests_total`, `voice_router_segments_total`, `voice_router_request_duration_seconds` and `voice_router_audio_seconds_total`, plus the Go and process metrics.

## Run and test locally

```bash
SPEACHES_URL=http://127.0.0.1:8000 go run ./cmd/voice-router
```

```bash
go vet ./... && go test -race ./...
```
