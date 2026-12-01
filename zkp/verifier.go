package zkp

import (
	"errors"
	"fmt"

	"sudokuzkp/sudoku"
)

// ErrRejected wraps every reason the verifier rejects a proof.
var ErrRejected = errors.New("proof rejected")

// ErrOutOfOrder is returned when protocol messages arrive in the wrong order.
var ErrOutOfOrder = errors.New("protocol message out of order")

type verifierState int

const (
	awaitingCommitments verifierState = iota
	awaitingChallenge
	awaitingOpening
)

// Verifier knows only the public graph (puzzle). Its state machine enforces
// commit → challenge → open, one edge per commitment.
type Verifier struct {
	graph       *sudoku.Graph
	state       verifierState
	commitments []Commitment
	challenge   int
}

// NewVerifier creates a verifier for the public graph g.
func NewVerifier(g *sudoku.Graph) *Verifier { return &Verifier{graph: g} }

// ReceiveCommitments accepts the prover's commitments for a new round.
func (v *Verifier) ReceiveCommitments(cs []Commitment) error {
	if v.state != awaitingCommitments {
		return ErrOutOfOrder
	}
	if len(cs) != v.graph.NumVertices {
		return fmt.Errorf("%w: got %d commitments, want %d", ErrRejected, len(cs), v.graph.NumVertices)
	}
	v.commitments = append([]Commitment(nil), cs...)
	v.state = awaitingChallenge
	return nil
}

// Challenge picks a uniformly random edge index.
func (v *Verifier) Challenge() (int, error) {
	if v.state != awaitingChallenge {
		return 0, ErrOutOfOrder
	}
	e, err := randInt(len(v.graph.Edges))
	if err != nil {
		return 0, err
	}
	v.challenge, v.state = e, awaitingOpening
	return e, nil
}

// ChallengeEdge challenges a chosen edge instead of a random one, for demos
// where a person picks. The soundness bound (CheatProbability) assumes uniform
// random challenges, so it does not strictly hold for human choices.
func (v *Verifier) ChallengeEdge(e int) error {
	if v.state != awaitingChallenge {
		return ErrOutOfOrder
	}
	if e < 0 || e >= len(v.graph.Edges) {
		return fmt.Errorf("edge %d out of range", e)
	}
	v.challenge, v.state = e, awaitingOpening
	return nil
}

// Verify checks the prover's opening and ends the round. A nil error means the
// round passed; errors wrapping ErrRejected mean the prover was caught.
func (v *Verifier) Verify(o EdgeOpening) error {
	if v.state != awaitingOpening {
		return ErrOutOfOrder
	}
	v.state = awaitingCommitments
	e := v.graph.Edges[v.challenge]
	if o.Edge != v.challenge || o.U.Vertex != e.U || o.V.Vertex != e.V {
		return fmt.Errorf("%w: opened edge %d (%d–%d), challenged %d (%d–%d)",
			ErrRejected, o.Edge, o.U.Vertex, o.V.Vertex, v.challenge, e.U, e.V)
	}
	for _, op := range []Opening{o.U, o.V} {
		if Commit(op.Color, op.Salt) != v.commitments[op.Vertex] {
			return fmt.Errorf("%w: opening of %s does not match its commitment", ErrRejected, v.graph.VertexName(op.Vertex))
		}
		if op.Color < 1 || op.Color > v.graph.NumColors {
			return fmt.Errorf("%w: %s has color %d, want 1..%d", ErrRejected, v.graph.VertexName(op.Vertex), op.Color, v.graph.NumColors)
		}
	}
	if o.U.Color == o.V.Color {
		return fmt.Errorf("%w: %s and %s share color %d", ErrRejected, v.graph.VertexName(e.U), v.graph.VertexName(e.V), o.U.Color)
	}
	return nil
}
