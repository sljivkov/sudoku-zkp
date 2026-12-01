package zkp

import (
	"errors"
	"fmt"
	"math"
)

// Round is the full transcript of one round, suitable for logging or rendering.
type Round struct {
	Index       int          `json:"index"`
	Commitments []Commitment `json:"commitments"`
	Challenge   int          `json:"challenge"`
	Opening     EdgeOpening  `json:"opening"`
	Accepted    bool         `json:"accepted"`
	Reason      string       `json:"reason,omitempty"`
}

// Result summarizes a run.
type Result struct {
	RoundsRun   int  `json:"roundsRun"`
	Accepted    bool `json:"accepted"`
	FailedRound int  `json:"failedRound"` // -1 when accepted
}

// Run executes up to rounds rounds, stopping at the first rejection. observe,
// if non-nil, receives each round's transcript. A non-nil error means the run
// itself broke (randomness failure, misuse), not that the prover was caught.
func Run(p *Prover, v *Verifier, rounds int, observe func(Round)) (Result, error) {
	for i := 0; i < rounds; i++ {
		r, err := step(p, v, i)
		if err != nil {
			return Result{RoundsRun: i}, err
		}
		if observe != nil {
			observe(r)
		}
		if !r.Accepted {
			return Result{RoundsRun: i + 1, FailedRound: i}, nil
		}
	}
	return Result{RoundsRun: rounds, Accepted: true, FailedRound: -1}, nil
}

func step(p *Prover, v *Verifier, i int) (Round, error) {
	r := Round{Index: i}
	var err error
	if r.Commitments, err = p.Commit(); err != nil {
		return r, fmt.Errorf("round %d commit: %w", i, err)
	}
	if err = v.ReceiveCommitments(r.Commitments); err != nil {
		return r, fmt.Errorf("round %d receive: %w", i, err)
	}
	if r.Challenge, err = v.Challenge(); err != nil {
		return r, fmt.Errorf("round %d challenge: %w", i, err)
	}
	if r.Opening, err = p.Open(r.Challenge); err != nil {
		return r, fmt.Errorf("round %d open: %w", i, err)
	}
	switch err = v.Verify(r.Opening); {
	case err == nil:
		r.Accepted = true
	case errors.Is(err, ErrRejected):
		r.Reason = err.Error()
	default:
		return r, fmt.Errorf("round %d verify: %w", i, err)
	}
	return r, nil
}

// CheatProbability bounds the chance that a prover with an invalid coloring
// survives k rounds: at least one of |E| edges is bad, so each round catches it
// with probability ≥ 1/|E|.
func CheatProbability(edges, rounds int) float64 {
	return math.Pow(1-1/float64(edges), float64(rounds))
}

// RoundsFor returns the smallest k with CheatProbability(edges, k) ≤ epsilon.
// Approximately |E|·ln(1/ε).
func RoundsFor(edges int, epsilon float64) int {
	if epsilon <= 0 || epsilon >= 1 || edges < 1 {
		panic("RoundsFor: need edges ≥ 1 and 0 < epsilon < 1")
	}
	if edges == 1 {
		return 1
	}
	return int(math.Ceil(math.Log(epsilon) / math.Log1p(-1/float64(edges))))
}
