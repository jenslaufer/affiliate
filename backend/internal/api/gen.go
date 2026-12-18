// Package api holds the code generated from api/openapi.yaml and the embedded spec.
package api

import _ "embed"

//go:generate go tool oapi-codegen -config cfg.yaml openapi.yaml

// SpecYAML is the OpenAPI contract, copied from api/openapi.yaml by `make gen`.
//
//go:embed openapi.yaml
var SpecYAML []byte
