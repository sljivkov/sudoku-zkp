package sudoku

import (
	"errors"
	"math/rand/v2"
)

// ErrNoSolution is returned when a puzzle cannot be completed.
var ErrNoSolution = errors.New("puzzle has no solution")

// Solve returns the first solution found.
func Solve(p *Puzzle) (*Puzzle, error) {
	x := newSearcher(p, 1, nil)
	if x == nil {
		return nil, ErrNoSolution
	}
	x.run()
	if x.first == nil {
		return nil, ErrNoSolution
	}
	return &Puzzle{BoxSize: p.BoxSize, Cells: x.first}, nil
}

// CountSolutions counts solutions, stopping once limit is reached.
func CountSolutions(p *Puzzle, limit int) int {
	x := newSearcher(p, limit, nil)
	if x == nil {
		return 0
	}
	x.run()
	return x.found
}

// Generate makes a random puzzle with a unique solution: it fills a random
// grid, then removes givens in random order while the solution stays unique.
func Generate(boxSize int, rng *rand.Rand) (puzzle, solution *Puzzle) {
	n := boxSize * boxSize
	x := newSearcher(&Puzzle{BoxSize: boxSize, Cells: make([]int, n*n)}, 1, rng)
	x.run()
	solution = &Puzzle{BoxSize: boxSize, Cells: x.first}
	puzzle = solution.Clone()
	for _, i := range rng.Perm(n * n) {
		v := puzzle.Cells[i]
		puzzle.Cells[i] = 0
		if CountSolutions(puzzle, 2) != 1 {
			puzzle.Cells[i] = v
		}
	}
	return puzzle, solution
}

// searcher is a backtracking solver that always branches on the empty cell
// with the fewest candidates.
type searcher struct {
	s     *Puzzle
	peers [][]int
	rng   *rand.Rand // nil: try values in order
	limit int
	found int
	first []int
}

// newSearcher returns nil if the givens already conflict.
func newSearcher(p *Puzzle, limit int, rng *rand.Rand) *searcher {
	s := p.Clone()
	peers := make([][]int, len(s.Cells))
	for i := range s.Cells {
		for j := range s.Cells {
			if s.SameUnit(i, j) {
				peers[i] = append(peers[i], j)
			}
		}
	}
	for i, v := range s.Cells {
		for _, j := range peers[i] {
			if v != 0 && s.Cells[j] == v {
				return nil
			}
		}
	}
	return &searcher{s: s, peers: peers, rng: rng, limit: limit}
}

func (x *searcher) run() {
	best, bestUsed, bestCount := -1, 0, x.s.Size()+1
	for i, v := range x.s.Cells {
		if v != 0 {
			continue
		}
		used := 0
		for _, j := range x.peers[i] {
			used |= 1 << x.s.Cells[j]
		}
		count := 0
		for val := 1; val <= x.s.Size(); val++ {
			if used&(1<<val) == 0 {
				count++
			}
		}
		if count == 0 {
			return // dead end
		}
		if count < bestCount {
			best, bestUsed, bestCount = i, used, count
		}
	}
	if best == -1 {
		x.found++
		if x.first == nil {
			x.first = append([]int(nil), x.s.Cells...)
		}
		return
	}
	vals := make([]int, 0, bestCount)
	for val := 1; val <= x.s.Size(); val++ {
		if bestUsed&(1<<val) == 0 {
			vals = append(vals, val)
		}
	}
	if x.rng != nil {
		x.rng.Shuffle(len(vals), func(i, j int) { vals[i], vals[j] = vals[j], vals[i] })
	}
	for _, val := range vals {
		if x.found >= x.limit {
			break
		}
		x.s.Cells[best] = val
		x.run()
	}
	x.s.Cells[best] = 0
}
