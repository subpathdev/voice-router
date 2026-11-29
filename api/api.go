// Package api embeds the OpenAPI description, the source of truth for the HTTP API.
package api

import _ "embed"

// YAML is api/openapi.yaml.
//
//go:embed openapi.yaml
var YAML []byte
