// Package web holds assets shared by the verifier and prover dashboards.
package web

import (
	"embed"
	"net/http"
)

//go:embed static
var staticFS embed.FS

// Static serves /static/... (htmx and the shared stylesheet).
func Static() http.Handler { return http.FileServerFS(staticFS) }
