// Package web holds assets shared by the verifier and prover dashboards.
package web

import (
	"embed"
	"fmt"
	"hash/fnv"
	"net/http"
	"strconv"
	"time"
)

//go:embed static
var staticFS embed.FS

// RevealHold is how long both pages keep showing a round's revealed colors
// before moving on to the next round, so an audience can follow along.
const RevealHold = 2 * time.Second

// Static serves /static/... (htmx and the shared stylesheet).
func Static() http.Handler { return http.FileServerFS(staticFS) }

// Version fingerprints the data a fragment is rendered from. Polling URLs
// carry it as ?v=…, so the server can tell the page is already up to date.
func Version(data any) string {
	h := fnv.New64a()
	fmt.Fprintf(h, "%+v", data)
	return strconv.FormatUint(h.Sum64(), 36)
}

// NotModified answers a poll whose ?v= matches version with 204 No Content,
// which htmx treats as "don't swap". Re-rendering identical HTML every few
// hundred milliseconds would reset hover states and make the page flicker.
func NotModified(w http.ResponseWriter, r *http.Request, version string) bool {
	if r.Method == http.MethodGet && r.URL.Query().Get("v") == version {
		w.WriteHeader(http.StatusNoContent)
		return true
	}
	return false
}
