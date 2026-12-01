package zkp

import (
	"errors"
	"fmt"

	"sudokuzkp/sudoku"
)

// ErrNotCommitted is returned when the prover is asked to open before
// committing, or to open a second edge from the same commitment.
var ErrNotCommitted = errors.New("prover has no active commitment")

// Opening reveals one committed vertex.
type Opening struct {
	Vertex int    `json:"vertex"`
	Color  int    `json:"color"`
	Salt   []byte `json:"salt"`
}

// EdgeOpening is the prover's answer to a challenge: both endpoints of one edge.
type EdgeOpening struct {
	Edge int     `json:"edge"`
	U    Opening `json:"u"`
	V    Opening `json:"v"`
}

// Prover holds the secret coloring. It does not check that the coloring is
// valid, so the same type models honest and cheating provers.
type Prover struct {
	graph    *sudoku.Graph
	coloring []int // secret witness

	// Per-round state; discarded after a single edge is opened.
	colors []int
	salts  [][]byte
	perm   []int // this round's color permutation (prover-side only, for display)
}

// NewProver creates a prover for graph g with the given vertex coloring.
func NewProver(g *sudoku.Graph, coloring []int) (*Prover, error) {
	if len(coloring) != g.NumVertices {
		return nil, fmt.Errorf("coloring has %d vertices, graph has %d", len(coloring), g.NumVertices)
	}
	return &Prover{graph: g, coloring: append([]int(nil), coloring...)}, nil
}

// Commit starts a round: it re-randomizes the colors with a fresh permutation
// and returns one salted commitment per vertex.
func (p *Prover) Commit() ([]Commitment, error) {
	perm, err := randomPermutation(p.graph.NumColors)
	if err != nil {
		return nil, err
	}
	p.perm = perm
	n := p.graph.NumVertices
	p.colors, p.salts = make([]int, n), make([][]byte, n)
	out := make([]Commitment, n)
	for v, c := range p.coloring {
		if c >= 1 && c <= len(perm) {
			c = perm[c-1]
		} // out-of-range colors (cheaters) pass through unchanged
		salt, err := newSalt()
		if err != nil {
			return nil, err
		}
		p.colors[v], p.salts[v] = c, salt
		out[v] = Commit(c, salt)
	}
	return out, nil
}

// Permutation returns the color permutation of the latest Commit: real color c
// was committed as perm[c-1]. It is the prover's own secret, exposed only so the
// prover's UI can show it.
func (p *Prover) Permutation() []int { return append([]int(nil), p.perm...) }

// Open reveals the two endpoints of the challenged edge, then forgets the
// round's colors and salts: a commitment can never be opened on a second edge,
// otherwise the verifier could learn the permuted coloring of a whole region.
func (p *Prover) Open(edge int) (EdgeOpening, error) {
	if p.colors == nil {
		return EdgeOpening{}, ErrNotCommitted
	}
	if edge < 0 || edge >= len(p.graph.Edges) {
		return EdgeOpening{}, fmt.Errorf("edge %d out of range", edge)
	}
	e := p.graph.Edges[edge]
	o := EdgeOpening{
		Edge: edge,
		U:    Opening{Vertex: e.U, Color: p.colors[e.U], Salt: p.salts[e.U]},
		V:    Opening{Vertex: e.V, Color: p.colors[e.V], Salt: p.salts[e.V]},
	}
	p.colors, p.salts = nil, nil
	return o, nil
}
