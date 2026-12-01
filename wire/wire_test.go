package wire

import (
	"net"
	"testing"

	"sudokuzkp/sudoku"
	"sudokuzkp/zkp"
)

// run plays both parties over an in-memory pipe and returns both views.
func run(t *testing.T, solve Solver, rounds int) (verifier, prover zkp.Result) {
	t.Helper()
	vc, pc := net.Pipe()
	defer vc.Close()
	type out struct {
		res zkp.Result
		err error
	}
	done := make(chan out, 1)
	go func() {
		defer pc.Close()
		r, err := Prove(pc, solve, nil, nil)
		done <- out{r, err}
	}()
	puzzle := sudoku.MustParse(2, sudoku.Example4Puzzle)
	verifier, err := Verify(vc, puzzle, rounds, nil)
	if err != nil {
		t.Fatalf("verifier: %v", err)
	}
	po := <-done
	if po.err != nil {
		t.Fatalf("prover: %v", po.err)
	}
	return verifier, po.res
}

func TestHonestOverPipe(t *testing.T) {
	v, p := run(t, sudoku.Solve, 2000)
	if !v.Accepted || !p.Accepted || v.RoundsRun != 2000 {
		t.Fatalf("verifier %+v, prover %+v", v, p)
	}
}

func TestCheaterOverPipe(t *testing.T) {
	cheat := func(*sudoku.Puzzle) (*sudoku.Puzzle, error) {
		return sudoku.MustParse(2, sudoku.Example4WrongCell), nil
	}
	v, p := run(t, cheat, 2000) // 3/80 bad edges: survives with prob ~1e-33
	if v.Accepted || p.Accepted || v.FailedRound != p.FailedRound {
		t.Fatalf("verifier %+v, prover %+v", v, p)
	}
}
