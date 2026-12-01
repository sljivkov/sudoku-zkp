package ui

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"sudokuzkp/sudoku"
	"sudokuzkp/zkp"
)

func get(t *testing.T, h http.Handler, path string) string {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
	if rec.Code != 200 {
		t.Fatalf("GET %s: status %d", path, rec.Code)
	}
	b, _ := io.ReadAll(rec.Body)
	return string(b)
}

func TestDashboardRendersSession(t *testing.T) {
	g := sudoku.BuildGraph(sudoku.MustParse(2, sudoku.Example4Puzzle))
	hub := NewHub(g, Settings{Rounds: 50})
	h := hub.Handler()

	if body := get(t, h, "/session/latest"); !strings.Contains(body, "Waiting for a prover") {
		t.Fatal("empty state missing")
	}
	for _, path := range []string{"/", "/sessions", "/static/htmx.min.js", "/static/style.css"} {
		get(t, h, path)
	}

	col, _ := g.ColoringFromGrid(sudoku.MustParse(2, sudoku.Example4Solution))
	p, _ := zkp.NewProver(g, col)
	id := hub.Start("test", 50)
	res, err := zkp.Run(p, zkp.NewVerifier(g), 50, func(r zkp.Round) { hub.Record(id, r) })
	hub.Finish(id, res, err)

	body := get(t, h, "/session/1")
	for _, want := range []string{"ACCEPTED", "50 / 50", "class=\"cell", "Recent rounds"} {
		if !strings.Contains(body, want) {
			t.Errorf("session page missing %q", want)
		}
	}
	if strings.Contains(body, "hx-trigger") {
		t.Error("finished session should not keep polling")
	}
	if !strings.Contains(get(t, h, "/session/latest"), "hx-trigger=\"every") {
		t.Error("follow view should poll")
	}
}
