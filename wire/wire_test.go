package wire

import (
	"net"
	"testing"

	"sudokuzkp/sudoku"
	"sudokuzkp/zkp"
)

// run plays both parties over an in-memory pipe and returns both views.
func run(t *testing.T, solve Solver, rounds int, hooks VerifierHooks) (verifier, prover zkp.Result) {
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
		r, err := Prove(pc, solve, ProverHooks{})
		done <- out{r, err}
	}()
	puzzle := sudoku.MustParse(2, sudoku.Example4Puzzle)
	verifier, err := Verify(vc, puzzle, rounds, hooks)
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
	v, p := run(t, sudoku.Solve, 2000, VerifierHooks{})
	if !v.Accepted || !p.Accepted || v.RoundsRun != 2000 {
		t.Fatalf("verifier %+v, prover %+v", v, p)
	}
}

func TestCheaterOverPipe(t *testing.T) {
	cheat := func(*sudoku.Puzzle) (*sudoku.Puzzle, error) {
		return sudoku.MustParse(2, sudoku.Example4WrongCell), nil
	}
	v, p := run(t, cheat, 2000, VerifierHooks{}) // 3/80 bad edges: survives with prob ~1e-33
	if v.Accepted || p.Accepted || v.FailedRound != p.FailedRound {
		t.Fatalf("verifier %+v, prover %+v", v, p)
	}
}

func TestChosenChallenges(t *testing.T) {
	choose := func(round int, _ []zkp.Commitment) (int, error) { return round * 7, nil }
	var seen []int
	hooks := VerifierHooks{Choose: choose, OnRound: func(r zkp.Round) { seen = append(seen, r.Challenge) }}
	v, _ := run(t, sudoku.Solve, 10, hooks)
	if !v.Accepted || len(seen) != 10 || seen[3] != 21 {
		t.Fatalf("result %+v, challenges %v", v, seen)
	}
}
