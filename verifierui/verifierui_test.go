package verifierui

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"sudokuzkp/sudoku"
	"sudokuzkp/web"
	"sudokuzkp/wire"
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
	puzzle := sudoku.MustParse(2, sudoku.Example4Puzzle)
	g := sudoku.BuildGraph(puzzle)
	hub := NewHub(puzzle, Settings{Rounds: 50})
	h := hub.Handler()

	if body := get(t, h, "/session/latest"); !strings.Contains(body, "Waiting for a prover") {
		t.Fatal("empty state missing")
	}
	for _, path := range []string{"/", "/sessions", "/static/htmx.min.js", "/static/style.css"} {
		get(t, h, path)
	}

	col, _ := g.ColoringFromGrid(sudoku.MustParse(2, sudoku.Example4Solution))
	p, _ := zkp.NewProver(g, col)
	id := hub.Start("test", puzzle, g, hub.Settings())
	res, err := zkp.Run(p, zkp.NewVerifier(g), 50, func(r zkp.Round) { hub.Record(id, r) })
	hub.Finish(id, res, err)

	body := get(t, h, "/session/1")
	for _, want := range []string{"ACCEPTED", "50 / 50", "<svg class=\"graph", "Recent rounds"} {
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

func post(t *testing.T, h http.Handler, path string) string {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", path, nil))
	if rec.Code != 200 {
		t.Fatalf("POST %s: status %d", path, rec.Code)
	}
	return rec.Body.String()
}

// A person picks A1–B1 by clicking both cells, then edge 5 by clicking its
// line; the prover must be challenged on exactly those.
func TestManualPick(t *testing.T) {
	puzzle := sudoku.MustParse(2, sudoku.Example4Puzzle)
	g := sudoku.BuildGraph(puzzle)
	hub := NewHub(puzzle, Settings{Rounds: 2, Mode: ModeManual})
	h := hub.Handler()
	id := hub.Start("test", puzzle, g, hub.Settings())

	vc, pc := net.Pipe()
	go func() { defer pc.Close(); _, _ = wire.Prove(pc, sudoku.Solve, wire.ProverHooks{}) }()
	var challenges []int
	done := make(chan zkp.Result)
	go func() {
		res, _ := wire.Verify(vc, puzzle, 2, wire.VerifierHooks{
			Choose:  hub.Chooser(id, time.Minute),
			OnRound: func(r zkp.Round) { hub.Record(id, r); challenges = append(challenges, r.Challenge) },
		})
		done <- res
	}()

	waitAwaiting := func() {
		for i := 0; i < 1000; i++ {
			if strings.Contains(get(t, h, "/session/1"), "Pick an edge") {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatal("never asked to pick")
	}
	waitAwaiting()
	if body := post(t, h, "/session/1/select?v=0"); !strings.Contains(body, "A1 selected") {
		t.Fatal("first click not registered")
	}
	// D4 (vertex 15) is not a neighbor of A1: ignored, A1 stays selected.
	if body := post(t, h, "/session/1/select?v=15"); !strings.Contains(body, "A1 selected") {
		t.Fatal("non-neighbor click changed the selection")
	}
	post(t, h, "/session/1/select?v=1")
	picked := time.Now()
	if body := get(t, h, "/sessions"); strings.Contains(body, "your pick") {
		t.Fatal("sessions list asks for a pick while the reveal is on screen")
	}
	waitAwaiting()
	if held := time.Since(picked); held < web.RevealHold {
		t.Fatalf("picker came back after %v; revealed colors must stay %v", held, web.RevealHold)
	}
	// Round 2: click the line of edge 5 directly.
	if body := get(t, h, "/session/1"); !strings.Contains(body, `/session/1/edge?e=5"`) {
		t.Fatal("cell edges are not clickable")
	}
	// The answer to the click must show the new edge, never round 1's reveal.
	if body := post(t, h, "/session/1/edge?e=5"); strings.Contains(body, "edge 0:") || !strings.Contains(body, "edge 5:") {
		t.Fatal("after picking edge 5 the page still shows the previous round's edge")
	}

	res := <-done
	if !res.Accepted || len(challenges) != 2 || challenges[0] != 0 || challenges[1] != 5 {
		t.Fatalf("result %+v, challenges %v (want [0 5]; edge 0 is A1–B1)", res, challenges)
	}
}

func TestNewPuzzle(t *testing.T) {
	hub := NewHub(sudoku.MustParse(2, sudoku.Example4Puzzle), Settings{Rounds: 5})
	body := post(t, hub.Handler(), "/puzzle?box=3")
	if p, _ := hub.Puzzle(); p.BoxSize != 3 || !strings.Contains(body, `hx-swap-oob="true"`) {
		t.Fatal("new 9×9 puzzle not generated or settings not refreshed")
	}
}

// A poll carrying the current version gets 204, so htmx leaves the DOM alone.
func TestPollNotModified(t *testing.T) {
	hub := NewHub(sudoku.MustParse(2, sudoku.Example4Puzzle), Settings{Rounds: 5})
	h := hub.Handler()
	body := get(t, h, "/session/latest")
	i := strings.Index(body, "/session/latest?v=")
	if i < 0 {
		t.Fatal("poll URL has no version")
	}
	url := body[i : i+strings.IndexByte(body[i:], '"')]
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", url, nil))
	if rec.Code != http.StatusNoContent {
		t.Fatalf("unchanged poll: status %d, want 204", rec.Code)
	}
	puzzle, g := hub.Puzzle()
	hub.Start("x", puzzle, g, hub.Settings())
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", url, nil))
	if rec.Code != 200 {
		t.Fatalf("changed state: status %d, want 200", rec.Code)
	}
}
