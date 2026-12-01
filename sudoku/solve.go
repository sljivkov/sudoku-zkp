package sudoku

import "errors"

// ErrNoSolution is returned when a puzzle cannot be completed.
var ErrNoSolution = errors.New("puzzle has no solution")

// Solve fills the puzzle by backtracking and returns the first solution found.
// Plenty fast for 4×4 and typical 9×9 puzzles.
func Solve(p *Puzzle) (*Puzzle, error) {
	s := p.Clone()
	if !s.fill(0) || p.CheckSolution(s) != nil { // CheckSolution also catches conflicting givens
		return nil, ErrNoSolution
	}
	return s, nil
}

func (s *Puzzle) fill(i int) bool {
	for i < len(s.Cells) && s.Cells[i] != 0 {
		i++
	}
	if i == len(s.Cells) {
		return true
	}
	for v := 1; v <= s.Size(); v++ {
		if s.canPlace(i, v) {
			s.Cells[i] = v
			if s.fill(i + 1) {
				return true
			}
		}
	}
	s.Cells[i] = 0
	return false
}

func (s *Puzzle) canPlace(i, v int) bool {
	for j, w := range s.Cells {
		if w == v && s.SameUnit(i, j) {
			return false
		}
	}
	return true
}
