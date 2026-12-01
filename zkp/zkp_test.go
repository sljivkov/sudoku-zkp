package zkp

import (
	"errors"
	"testing"

	"sudokuzkp/sudoku"
)

func setup(t *testing.T, grid string) (*sudoku.Graph, *Prover, *Verifier) {
	t.Helper()
	g := sudoku.BuildGraph(sudoku.MustParse(2, sudoku.Example4Puzzle))
	col, err := g.ColoringFromGrid(sudoku.MustParse(2, grid))
	if err != nil {
		t.Fatal(err)
	}
	p, err := NewProver(g, col)
	if err != nil {
		t.Fatal(err)
	}
	return g, p, NewVerifier(g)
}

func TestCommit(t *testing.T) {
	s1, s2 := make([]byte, SaltSize), make([]byte, SaltSize)
	s2[0] = 1
	if Commit(1, s1) != Commit(1, s1) {
		t.Error("commitment not deterministic")
	}
	if Commit(1, s1) == Commit(1, s2) || Commit(1, s1) == Commit(2, s1) {
		t.Error("commitment ignores salt or color")
	}
	var c Commitment
	if err := c.UnmarshalText([]byte(Commit(3, s1).String())); err != nil || c != Commit(3, s1) {
		t.Errorf("hex round-trip failed: %v", err)
	}
}

func TestHonestProverAccepted(t *testing.T) {
	g, p, v := setup(t, sudoku.Example4Solution)
	k := RoundsFor(len(g.Edges), 1e-9)
	res, err := Run(p, v, k, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Accepted || res.RoundsRun != k {
		t.Fatalf("honest prover rejected: %+v", res)
	}
}

// Each cheater survives k rounds with probability ≤ 1e-9, so these are reliable.
func TestCheatersCaught(t *testing.T) {
	for _, grid := range []string{sudoku.Example4WrongCell, sudoku.Example4IgnoresGiven} {
		g, p, v := setup(t, grid)
		var reason string
		res, err := Run(p, v, RoundsFor(len(g.Edges), 1e-9), func(r Round) { reason = r.Reason })
		if err != nil {
			t.Fatal(err)
		}
		if res.Accepted {
			t.Errorf("%s: cheater accepted", grid)
		}
		t.Logf("%s caught in round %d: %s", grid, res.FailedRound, reason)
	}
}

func TestOneEdgePerCommitment(t *testing.T) {
	_, p, _ := setup(t, sudoku.Example4Solution)
	if _, err := p.Open(0); !errors.Is(err, ErrNotCommitted) {
		t.Fatalf("open before commit: %v", err)
	}
	if _, err := p.Commit(); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Open(0); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Open(1); !errors.Is(err, ErrNotCommitted) {
		t.Fatalf("second open from same commitment: %v", err)
	}
}

func TestVerifierRejectsTampering(t *testing.T) {
	tamper := map[string]func(o *EdgeOpening){
		"wrong color":    func(o *EdgeOpening) { o.U.Color = o.U.Color%4 + 1 },
		"wrong salt":     func(o *EdgeOpening) { o.V.Salt = make([]byte, SaltSize) },
		"swapped vertex": func(o *EdgeOpening) { o.U, o.V = o.V, o.U },
	}
	for name, f := range tamper {
		_, p, v := setup(t, sudoku.Example4Solution)
		cs, _ := p.Commit()
		if err := v.ReceiveCommitments(cs); err != nil {
			t.Fatal(err)
		}
		e, _ := v.Challenge()
		o, _ := p.Open(e)
		f(&o)
		if err := v.Verify(o); !errors.Is(err, ErrRejected) {
			t.Errorf("%s: got %v, want rejection", name, err)
		}
	}
}

func TestVerifierOrder(t *testing.T) {
	_, _, v := setup(t, sudoku.Example4Solution)
	if _, err := v.Challenge(); !errors.Is(err, ErrOutOfOrder) {
		t.Errorf("challenge before commitments: %v", err)
	}
	if err := v.Verify(EdgeOpening{}); !errors.Is(err, ErrOutOfOrder) {
		t.Errorf("verify before challenge: %v", err)
	}
}

// Fresh permutation every round: the colors revealed on a fixed edge must vary,
// otherwise repeated rounds would leak the real values.
func TestColorsRerandomized(t *testing.T) {
	_, p, _ := setup(t, sudoku.Example4Solution)
	seen := map[[2]int]bool{}
	for i := 0; i < 200; i++ {
		if _, err := p.Commit(); err != nil {
			t.Fatal(err)
		}
		o, _ := p.Open(0)
		seen[[2]int{o.U.Color, o.V.Color}] = true
	}
	// 4·3 = 12 ordered pairs of distinct colors are possible.
	if len(seen) < 10 {
		t.Errorf("only %d distinct color pairs in 200 rounds", len(seen))
	}
}

func TestRoundsFor(t *testing.T) {
	for _, e := range []int{56, 80, 810} {
		for _, eps := range []float64{1e-3, 1e-9, 0x1p-40} {
			k := RoundsFor(e, eps)
			if CheatProbability(e, k) > eps || CheatProbability(e, k-1) <= eps {
				t.Errorf("RoundsFor(%d, %g)=%d not minimal", e, eps, k)
			}
		}
	}
}
