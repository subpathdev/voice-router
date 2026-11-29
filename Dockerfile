FROM golang:1.27.4-alpine AS build
ARG VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /voice-router ./cmd/voice-router

# A static binary (the language models are compiled in) plus the CA bundle, in case
# speaches is reached over HTTPS.
FROM scratch
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /voice-router /voice-router
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/voice-router"]
