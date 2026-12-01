package proverui

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"sudokuzkp/sudoku"
	"sudokuzkp/wire"
	"sudokuzkp/zkp"
)

func do(t *testing.T, h http.Handler, method, path string, form url.Values) string {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("%s %s: status %d", method, path, rec.Code)
	}
	return rec.Body.String()
}

// prove runs a verifier over a pipe against a prover whose grid comes from the page.
func prove(t *testing.T, fill func(h http.Handler, p *sudoku.Puzzle)) (zkp.Result, *Hub) {
	t.Helper()
	puzzle := sudoku.MustParse(2, sudoku.Example4Puzzle)
	hub := NewHub("pipe")
	h := hub.Handler()
	vc, pc := net.Pipe()
	go func() {
		res, err := wire.Prove(pc, hub.Solver(), hub.Hooks())
		pc.Close()
		hub.Finish(res, err)
	}()
	done := make(chan zkp.Result)
	go func() { res, _ := wire.Verify(vc, puzzle, 300, wire.VerifierHooks{}); done <- res }()

	for i := 0; !strings.Contains(do(t, h, "GET", "/state", nil), "Solve the puzzle"); i++ {
		if i > 200 {
			t.Fatal("puzzle never shown")
		}
		time.Sleep(5 * time.Millisecond)
	}
	fill(h, puzzle)
	return <-done, hub
}

func formFor(grid *sudoku.Puzzle) url.Values {
	f := url.Values{}
	for i, v := range grid.Cells {
		f.Set(fmt.Sprintf("c%d", i), fmt.Sprint(v))
	}
	return f
}

func TestTypedSolutionAccepted(t *testing.T) {
	res, hub := prove(t, func(h http.Handler, p *sudoku.Puzzle) {
		if body := do(t, h, "POST", "/submit", url.Values{"c1": {"2"}}); !strings.Contains(body, "Fill every cell") {
			t.Error("incomplete grid not refused")
		}
		do(t, h, "POST", "/submit", formFor(sudoku.MustParse(2, sudoku.Example4Solution)))
	})
	if !res.Accepted {
		t.Fatalf("typed solution rejected: %+v", res)
	}
	time.Sleep(20 * time.Millisecond) // let Finish land
	if body := do(t, hub.Handler(), "GET", "/state", nil); !strings.Contains(body, "ACCEPTED") {
		t.Error("page does not show acceptance")
	}
}

func TestTypedWrongGridRejected(t *testing.T) {
	res, _ := prove(t, func(h http.Handler, p *sudoku.Puzzle) {
		do(t, h, "POST", "/submit", formFor(sudoku.MustParse(2, sudoku.Example4WrongCell)))
	})
	if res.Accepted {
		t.Fatal("wrong grid accepted")
	}
}

func TestAutofill(t *testing.T) {
	res, _ := prove(t, func(h http.Handler, p *sudoku.Puzzle) {
		body := do(t, h, "POST", "/autofill", nil)
		if !strings.Contains(body, `name="c1" inputmode="numeric" maxlength="1" value="2"`) {
			t.Error("autofill did not fill the form")
		}
		do(t, h, "POST", "/submit", formFor(sudoku.MustParse(2, sudoku.Example4Solution)))
	})
	if !res.Accepted {
		t.Fatal("rejected")
	}
}
