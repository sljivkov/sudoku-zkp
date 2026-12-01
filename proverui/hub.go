// Package proverui is the prover's web page (Go + htmx): a person receives the
// verifier's puzzle, types a solution, and then watches each round from the
// prover's side — the secret grid, this round's color shuffle and exactly
// which two cells were revealed.
package proverui

import (
	"strconv"
	"sync"
	"time"

	"sudokuzkp/sudoku"
	"sudokuzkp/wire"
	"sudokuzkp/zkp"
)

// Phases of the prover page.
const (
	PhaseConnecting = "connecting"
	PhaseSolving    = "solving"
	PhaseProving    = "proving"
	PhaseAccepted   = "accepted"
	PhaseRejected   = "rejected"
	PhaseError      = "error"
)

const logSize = 15

type logEntry struct {
	Index    int
	Edge     sudoku.Edge
	ColorU   int
	ColorV   int
	Accepted bool
	Reason   string
	Answered bool
}

// Hub holds the prover's state; safe for concurrent use.
type Hub struct {
	mu           sync.Mutex
	verifierAddr string
	phase        string
	err          string

	puzzle    *sudoku.Puzzle
	draft     []int // what the person has typed so far (0 = empty)
	formErr   string
	submitted chan *sudoku.Puzzle
	retry     chan struct{} // "Connect again" pressed

	graph   *sudoku.Graph
	grid    *sudoku.Puzzle
	rounds  int
	round   int   // round in progress (0-based)
	perm    []int // this round's shuffle
	waiting bool  // committed, waiting for challenge / verdict
	last    *zkp.Round
	log     []logEntry
	started time.Time
	updated time.Time // last commit or verdict

	// The finished round, kept on screen for web.RevealHold after its verdict.
	revealedAt time.Time
	lastPerm   []int
	ended      time.Time
}

func NewHub(verifierAddr string) *Hub {
	return &Hub{verifierAddr: verifierAddr, phase: PhaseConnecting,
		submitted: make(chan *sudoku.Puzzle, 1), retry: make(chan struct{}, 1)}
}

// Solver shows the puzzle on the page and blocks until the person submits a grid.
func (h *Hub) Solver() wire.Solver {
	return func(p *sudoku.Puzzle) (*sudoku.Puzzle, error) {
		h.mu.Lock()
		// Reconnected to the same puzzle: keep what was typed.
		if h.puzzle == nil || h.puzzle.String() != p.String() {
			h.draft = append([]int(nil), p.Cells...)
		}
		h.puzzle, h.phase = p, PhaseSolving
		h.mu.Unlock()
		return <-h.submitted, nil
	}
}

// Hooks lets the page follow the proof.
func (h *Hub) Hooks() wire.ProverHooks {
	return wire.ProverHooks{
		OnStart: func(s wire.Session) {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.graph, h.grid, h.rounds, h.phase, h.started = s.Graph, s.Grid, s.Rounds, PhaseProving, time.Now()
		},
		OnCommit: func(round int, perm []int) {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.round, h.perm, h.waiting, h.updated = round, perm, true, time.Now()
		},
		OnRound: func(r zkp.Round) {
			h.mu.Lock()
			defer h.mu.Unlock()
			h.waiting, h.last, h.updated = false, &r, time.Now()
			h.revealedAt, h.lastPerm = h.updated, h.perm
			e := logEntry{Index: r.Index, Accepted: r.Accepted, Reason: r.Reason, Answered: r.Opening.U.Salt != nil}
			if e.Answered {
				e.Edge, e.ColorU, e.ColorV = h.graph.Edges[r.Challenge], r.Opening.U.Color, r.Opening.V.Color
			}
			h.log = append([]logEntry{e}, h.log...)
			if len(h.log) > logSize {
				h.log = h.log[:logSize]
			}
		},
	}
}

// Finish records the outcome of the session.
func (h *Hub) Finish(res zkp.Result, err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.ended, h.waiting = time.Now(), false
	switch {
	case err != nil:
		h.phase, h.err = PhaseError, err.Error()
	case res.Accepted:
		h.phase = PhaseAccepted
	default:
		h.phase = PhaseRejected
	}
}

// Retry blocks until the person presses "Connect again" after a session ended.
func (h *Hub) Retry() { <-h.retry }

// requestRetry is the "Connect again" button.
func (h *Hub) requestRetry() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.phase != PhaseError && h.phase != PhaseAccepted && h.phase != PhaseRejected {
		return
	}
	select {
	case h.retry <- struct{}{}:
	default:
	}
}

// Reset clears the finished session before reconnecting. The puzzle and the
// typed grid are kept so an unchanged puzzle doesn't have to be solved again.
func (h *Hub) Reset() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.phase, h.err, h.formErr = PhaseConnecting, "", ""
	h.graph, h.grid, h.rounds, h.round, h.perm, h.waiting = nil, nil, 0, 0, nil, false
	h.last, h.log, h.lastPerm = nil, nil, nil
	h.started, h.updated, h.revealedAt, h.ended = time.Time{}, time.Time{}, time.Time{}, time.Time{}
	select {
	case <-h.submitted:
	default:
	}
}

// submit validates the typed grid and hands it to the waiting Solver.
func (h *Hub) submit(values []int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.phase != PhaseSolving {
		return
	}
	n := h.puzzle.Size()
	h.draft = values
	for _, v := range values {
		if v < 1 || v > n {
			h.formErr = "Fill every cell with a number from 1 to " + strconv.Itoa(n) + "."
			return
		}
	}
	h.formErr = ""
	h.phase = PhaseProving
	h.submitted <- &sudoku.Puzzle{BoxSize: h.puzzle.BoxSize, Cells: values}
}

// autofill puts the real solution in the form; the person can still change cells.
func (h *Hub) autofill() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.phase != PhaseSolving {
		return
	}
	if s, err := sudoku.Solve(h.puzzle); err == nil {
		h.draft, h.formErr = s.Cells, ""
	}
}
