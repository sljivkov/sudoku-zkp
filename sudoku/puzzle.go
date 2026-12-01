// Package sudoku models n²×n² sudoku puzzles and their reduction to graph coloring.
package sudoku

import (
	"errors"
	"fmt"
	"strings"
)

// Puzzle is an n²×n² sudoku grid stored row-major. A cell value of 0 means empty.
// BoxSize is n: boxes are n×n and the grid is n²×n² (BoxSize 2 → 4×4, BoxSize 3 → 9×9).
type Puzzle struct {
	BoxSize int   `json:"boxSize"`
	Cells   []int `json:"cells"`
}

// Size is the side length of the grid (and the number of values/colors).
func (p *Puzzle) Size() int { return p.BoxSize * p.BoxSize }

// NumCells is Size².
func (p *Puzzle) NumCells() int { return p.Size() * p.Size() }

// Row, Col and Box return the unit indexes of cell i.
func (p *Puzzle) Row(i int) int { return i / p.Size() }
func (p *Puzzle) Col(i int) int { return i % p.Size() }
func (p *Puzzle) Box(i int) int {
	return (p.Row(i)/p.BoxSize)*p.BoxSize + p.Col(i)/p.BoxSize
}

// Parse reads a grid from text. Digits 1–9 are values, '.' or '0' is empty;
// whitespace and '/' are ignored, so "1..4/.4../..4./4..1" is a valid 4×4 grid.
func Parse(boxSize int, s string) (*Puzzle, error) {
	if boxSize < 2 || boxSize > 3 {
		return nil, fmt.Errorf("box size %d not supported (2 or 3)", boxSize)
	}
	p := &Puzzle{BoxSize: boxSize}
	for _, r := range s {
		switch {
		case r == '.' || r == '0':
			p.Cells = append(p.Cells, 0)
		case r >= '1' && r <= '9':
			v := int(r - '0')
			if v > p.Size() {
				return nil, fmt.Errorf("value %d out of range 1..%d", v, p.Size())
			}
			p.Cells = append(p.Cells, v)
		case r == '/' || r == ' ' || r == '\n' || r == '\t' || r == '\r':
		default:
			return nil, fmt.Errorf("unexpected character %q", r)
		}
	}
	if err := p.Validate(); err != nil {
		return nil, err
	}
	return p, nil
}

// Validate checks shape and value ranges; use it on puzzles from untrusted input.
func (p *Puzzle) Validate() error {
	if p.BoxSize < 2 || p.BoxSize > 3 {
		return fmt.Errorf("box size %d not supported (2 or 3)", p.BoxSize)
	}
	if len(p.Cells) != p.NumCells() {
		return fmt.Errorf("got %d cells, want %d", len(p.Cells), p.NumCells())
	}
	for i, v := range p.Cells {
		if v < 0 || v > p.Size() {
			return fmt.Errorf("cell %d has value %d, want 0..%d", i, v, p.Size())
		}
	}
	return nil
}

// Clone returns a deep copy.
func (p *Puzzle) Clone() *Puzzle {
	return &Puzzle{BoxSize: p.BoxSize, Cells: append([]int(nil), p.Cells...)}
}

// MustParse is Parse that panics; for fixtures.
func MustParse(boxSize int, s string) *Puzzle {
	p, err := Parse(boxSize, s)
	if err != nil {
		panic(err)
	}
	return p
}

// String renders the grid with box separators.
func (p *Puzzle) String() string {
	var b strings.Builder
	n := p.Size()
	for r := 0; r < n; r++ {
		if r > 0 && r%p.BoxSize == 0 {
			b.WriteString(strings.Repeat("-", 2*n+2*(p.BoxSize-1)-1) + "\n")
		}
		for c := 0; c < n; c++ {
			if c > 0 && c%p.BoxSize == 0 {
				b.WriteString("| ")
			}
			if v := p.Cells[r*n+c]; v == 0 {
				b.WriteString(". ")
			} else {
				fmt.Fprintf(&b, "%d ", v)
			}
		}
		b.WriteString("\n")
	}
	return b.String()
}

// SameUnit reports whether two distinct cells share a row, column or box.
func (p *Puzzle) SameUnit(i, j int) bool {
	return i != j && (p.Row(i) == p.Row(j) || p.Col(i) == p.Col(j) || p.Box(i) == p.Box(j))
}

// CheckSolution reports why sol is not a solution of p, or nil if it is.
func (p *Puzzle) CheckSolution(sol *Puzzle) error {
	if sol.BoxSize != p.BoxSize || len(sol.Cells) != len(p.Cells) {
		return errors.New("size mismatch")
	}
	for i, v := range sol.Cells {
		if v < 1 || v > p.Size() {
			return fmt.Errorf("cell %d has value %d, want 1..%d", i, v, p.Size())
		}
		if g := p.Cells[i]; g != 0 && g != v {
			return fmt.Errorf("cell %d is %d but given is %d", i, v, g)
		}
	}
	for i := range sol.Cells {
		for j := i + 1; j < len(sol.Cells); j++ {
			if p.SameUnit(i, j) && sol.Cells[i] == sol.Cells[j] {
				return fmt.Errorf("cells %d and %d share a unit and both are %d", i, j, sol.Cells[i])
			}
		}
	}
	return nil
}
