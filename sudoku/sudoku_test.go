package sudoku

import (
	"math/rand/v2"
	"testing"
)

func TestParse(t *testing.T) {
	p := MustParse(2, Example4Puzzle)
	if p.Size() != 4 || len(p.Cells) != 16 || p.Cells[0] != 1 || p.Cells[3] != 4 || p.Cells[1] != 0 {
		t.Fatalf("bad parse: %+v", p)
	}
	for _, bad := range []string{"123", "1..5/..../..../....", "1x../..../..../...."} {
		if _, err := Parse(2, bad); err == nil {
			t.Errorf("Parse(%q) succeeded, want error", bad)
		}
	}
}

func TestCheckSolution(t *testing.T) {
	p := MustParse(2, Example4Puzzle)
	if err := p.CheckSolution(MustParse(2, Example4Solution)); err != nil {
		t.Fatalf("valid solution rejected: %v", err)
	}
	for _, s := range []string{Example4WrongCell, Example4IgnoresGiven} {
		if err := p.CheckSolution(MustParse(2, s)); err == nil {
			t.Errorf("invalid grid %q accepted", s)
		}
	}
	// IgnoresGiven is still a valid sudoku on its own.
	empty := MustParse(2, "..../..../..../....")
	if err := empty.CheckSolution(MustParse(2, Example4IgnoresGiven)); err != nil {
		t.Errorf("IgnoresGiven should be a valid grid: %v", err)
	}
}

func countKind(g *Graph, k EdgeKind) int {
	n := 0
	for _, e := range g.Edges {
		if e.Kind == k {
			n++
		}
	}
	return n
}

func TestGraphEdgeCounts(t *testing.T) {
	g := BuildGraph(MustParse(2, Example4Puzzle))
	// 16 cells × degree 7 / 2 = 56; K4 on anchors = 6; 6 givens × 3 = 18.
	if c, a, gv := countKind(g, EdgeCell), countKind(g, EdgeAnchor), countKind(g, EdgeGiven); c != 56 || a != 6 || gv != 18 {
		t.Fatalf("edge counts cell=%d anchor=%d given=%d, want 56/6/18", c, a, gv)
	}
	if g.NumVertices != 20 {
		t.Fatalf("NumVertices=%d, want 20", g.NumVertices)
	}
	g9 := BuildGraph(MustParse(3, "................................................................................."))
	if c := countKind(g9, EdgeCell); c != 810 {
		t.Fatalf("9×9 cell edges=%d, want 810", c)
	}
}

func TestBadEdges(t *testing.T) {
	g := BuildGraph(MustParse(2, Example4Puzzle))
	cases := []struct {
		grid    string
		wantBad int
	}{
		{Example4Solution, 0},
		{Example4WrongCell, 3},    // row, column and box conflicts
		{Example4IgnoresGiven, 1}, // cell 15 vs anchor for value 3
	}
	for _, c := range cases {
		col, err := g.ColoringFromGrid(MustParse(2, c.grid))
		if err != nil {
			t.Fatal(err)
		}
		if bad := g.BadEdges(col); len(bad) != c.wantBad {
			t.Errorf("%s: %d bad edges, want %d", c.grid, len(bad), c.wantBad)
		}
	}
}

func TestSolve(t *testing.T) {
	p := MustParse(2, Example4Puzzle)
	s, err := Solve(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.CheckSolution(s); err != nil {
		t.Fatalf("Solve returned invalid grid: %v", err)
	}
	if p.Cells[1] != 0 {
		t.Fatal("Solve mutated its input")
	}
	if _, err := Solve(MustParse(2, "11../..../..../....")); err != ErrNoSolution {
		t.Fatalf("conflicting givens: got %v", err)
	}
	p9 := MustParse(3, "53..7..../6..195.../.98....6./8...6...3/4..8.3..1/7...2...6/.6....28./...419..5/....8..79")
	s9, err := Solve(p9)
	if err != nil || p9.CheckSolution(s9) != nil {
		t.Fatalf("9×9 solve failed: %v", err)
	}
}

func TestGenerate(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	for _, box := range []int{2, 3} {
		for i := 0; i < 5; i++ {
			p, sol := Generate(box, rng)
			if err := p.CheckSolution(sol); err != nil {
				t.Fatalf("box %d: solution invalid: %v", box, err)
			}
			if n := CountSolutions(p, 2); n != 1 {
				t.Fatalf("box %d: %d solutions, want 1", box, n)
			}
			givens := 0
			for _, v := range p.Cells {
				if v != 0 {
					givens++
				}
			}
			t.Logf("box %d: %d givens", box, givens)
		}
	}
}
