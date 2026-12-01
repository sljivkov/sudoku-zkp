// Package wire runs the sudoku ZKP between two parties over any stream
// (TCP socket, net.Pipe, ...). Messages are newline-delimited JSON in a fixed order:
//
//	verifier → prover   Hello        puzzle + number of rounds
//	prover   → verifier Ready        prover found a grid (or gives up)
//	repeat Rounds times:
//	  prover   → verifier Commit       one commitment per vertex
//	  verifier → prover   Challenge    random edge (or abort)
//	  prover   → verifier Opening      both endpoints of that edge
//	  verifier → prover   Verdict      round accepted / rejected (stop)
//
// Both sides build the graph from the puzzle themselves; nothing about the
// graph is taken from the other party.
package wire

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"sudokuzkp/sudoku"
	"sudokuzkp/zkp"
)

type Hello struct {
	Puzzle *sudoku.Puzzle `json:"puzzle"`
	Rounds int            `json:"rounds"`
}

type Ready struct {
	Error string `json:"error,omitempty"`
}

type Commit struct {
	Commitments []zkp.Commitment `json:"commitments"`
}

type Challenge struct {
	Edge  int    `json:"edge"`
	Abort string `json:"abort,omitempty"`
}

type Verdict struct {
	Accepted bool   `json:"accepted"`
	Reason   string `json:"reason,omitempty"`
}

// MaxRounds caps what a prover agrees to run, so a verifier can't keep it busy forever.
const MaxRounds = 1_000_000

type conn struct {
	enc *json.Encoder
	dec *json.Decoder
}

func newConn(rw io.ReadWriter) *conn {
	return &conn{enc: json.NewEncoder(rw), dec: json.NewDecoder(rw)}
}

func (c *conn) send(v any) error { return c.enc.Encode(v) }
func (c *conn) recv(v any) error { return c.dec.Decode(v) }

// VerifierHooks customizes the verifier side; every field is optional.
type VerifierHooks struct {
	// Choose picks the challenged edge after the commitments arrive. Nil means
	// uniformly random, which is what the soundness bound assumes.
	Choose func(round int, commitments []zkp.Commitment) (int, error)
	// OnRound sees each finished round.
	OnRound func(zkp.Round)
}

// Verify runs the verifier side: sends the puzzle, then checks `rounds` rounds.
// A non-nil error means the session broke, not that the prover was caught —
// that is Result.Accepted == false.
func Verify(rw io.ReadWriter, puzzle *sudoku.Puzzle, rounds int, hooks VerifierHooks) (zkp.Result, error) {
	c := newConn(rw)
	if err := c.send(Hello{Puzzle: puzzle, Rounds: rounds}); err != nil {
		return zkp.Result{}, err
	}
	var ready Ready
	if err := c.recv(&ready); err != nil {
		return zkp.Result{}, err
	}
	if ready.Error != "" {
		return zkp.Result{}, fmt.Errorf("prover gave up: %s", ready.Error)
	}

	v := zkp.NewVerifier(sudoku.BuildGraph(puzzle))
	for i := 0; i < rounds; i++ {
		r := zkp.Round{Index: i}
		var cm Commit
		if err := c.recv(&cm); err != nil {
			return zkp.Result{RoundsRun: i}, err
		}
		r.Commitments = cm.Commitments

		if err := v.ReceiveCommitments(cm.Commitments); err != nil {
			r.Reason = err.Error()
			_ = c.send(Challenge{Abort: r.Reason})
		} else {
			if hooks.Choose == nil {
				r.Challenge, err = v.Challenge()
			} else if r.Challenge, err = hooks.Choose(i, cm.Commitments); err == nil {
				err = v.ChallengeEdge(r.Challenge)
			}
			if err != nil {
				_ = c.send(Challenge{Abort: "verifier: " + err.Error()})
				return zkp.Result{RoundsRun: i}, err
			}
			if err := c.send(Challenge{Edge: r.Challenge}); err != nil {
				return zkp.Result{RoundsRun: i}, err
			}
			if err := c.recv(&r.Opening); err != nil {
				return zkp.Result{RoundsRun: i}, err
			}
			switch err := v.Verify(r.Opening); {
			case err == nil:
				r.Accepted = true
			case errors.Is(err, zkp.ErrRejected):
				r.Reason = err.Error()
			default:
				return zkp.Result{RoundsRun: i}, err
			}
			if err := c.send(Verdict{Accepted: r.Accepted, Reason: r.Reason}); err != nil {
				return zkp.Result{RoundsRun: i}, err
			}
		}
		if hooks.OnRound != nil {
			hooks.OnRound(r)
		}
		if !r.Accepted {
			return zkp.Result{RoundsRun: i + 1, FailedRound: i}, nil
		}
	}
	return zkp.Result{RoundsRun: rounds, Accepted: true, FailedRound: -1}, nil
}

// Solver produces the grid the prover will try to prove. An honest prover uses
// sudoku.Solve; demos plug in cheating strategies.
type Solver func(*sudoku.Puzzle) (*sudoku.Puzzle, error)

// Session is what the prover learned from Hello and its own solving step.
type Session struct {
	Puzzle *sudoku.Puzzle
	Grid   *sudoku.Puzzle // prover's secret grid
	Graph  *sudoku.Graph
	Rounds int
}

// ProverHooks lets a UI follow the prover side; every field is optional.
type ProverHooks struct {
	OnStart  func(Session)               // prover has its grid, proof begins
	OnCommit func(round int, perm []int) // commitments sent; perm is this round's secret shuffle
	OnRound  func(zkp.Round)             // round finished
}

// Prove runs the prover side.
func Prove(rw io.ReadWriter, solve Solver, hooks ProverHooks) (zkp.Result, error) {
	c := newConn(rw)
	var hello Hello
	if err := c.recv(&hello); err != nil {
		return zkp.Result{}, err
	}
	if hello.Puzzle == nil {
		return zkp.Result{}, errors.New("verifier sent no puzzle")
	}
	if err := hello.Puzzle.Validate(); err != nil {
		return zkp.Result{}, fmt.Errorf("verifier sent bad puzzle: %w", err)
	}
	if hello.Rounds < 1 || hello.Rounds > MaxRounds {
		return zkp.Result{}, fmt.Errorf("verifier asked for %d rounds, allowed 1..%d", hello.Rounds, MaxRounds)
	}

	g := sudoku.BuildGraph(hello.Puzzle)
	grid, err := solve(hello.Puzzle)
	var coloring []int
	if err == nil {
		coloring, err = g.ColoringFromGrid(grid)
	}
	if err != nil {
		_ = c.send(Ready{Error: err.Error()})
		return zkp.Result{}, err
	}
	p, err := zkp.NewProver(g, coloring)
	if err != nil {
		return zkp.Result{}, err
	}
	if err := c.send(Ready{}); err != nil {
		return zkp.Result{}, err
	}
	if hooks.OnStart != nil {
		hooks.OnStart(Session{Puzzle: hello.Puzzle, Grid: grid, Graph: g, Rounds: hello.Rounds})
	}

	for i := 0; i < hello.Rounds; i++ {
		r := zkp.Round{Index: i}
		if r.Commitments, err = p.Commit(); err != nil {
			return zkp.Result{RoundsRun: i}, err
		}
		if err := c.send(Commit{Commitments: r.Commitments}); err != nil {
			return zkp.Result{RoundsRun: i}, err
		}
		if hooks.OnCommit != nil {
			hooks.OnCommit(i, p.Permutation())
		}
		var ch Challenge
		if err := c.recv(&ch); err != nil {
			return zkp.Result{RoundsRun: i}, err
		}
		if ch.Abort == "" {
			r.Challenge = ch.Edge
			if r.Opening, err = p.Open(ch.Edge); err != nil {
				return zkp.Result{RoundsRun: i}, err
			}
			if err := c.send(r.Opening); err != nil {
				return zkp.Result{RoundsRun: i}, err
			}
			var vd Verdict
			if err := c.recv(&vd); err != nil {
				return zkp.Result{RoundsRun: i}, err
			}
			r.Accepted, r.Reason = vd.Accepted, vd.Reason
		} else {
			r.Reason = ch.Abort
		}
		if hooks.OnRound != nil {
			hooks.OnRound(r)
		}
		if !r.Accepted {
			return zkp.Result{RoundsRun: i + 1, FailedRound: i}, nil
		}
	}
	return zkp.Result{RoundsRun: hello.Rounds, Accepted: true, FailedRound: -1}, nil
}
