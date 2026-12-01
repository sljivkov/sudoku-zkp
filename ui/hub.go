// Package ui is the verifier's web dashboard (Go + htmx). The TCP side reports
// every proof session to a Hub; the HTTP side renders snapshots of it.
package ui

import (
	"sync"
	"time"

	"sudokuzkp/sudoku"
	"sudokuzkp/zkp"
)

// Settings apply to the next prover that connects.
type Settings struct {
	Rounds int
	Delay  time.Duration
}

const logSize = 15

type logEntry struct {
	Index     int
	EdgeIndex int
	Edge      sudoku.Edge
	ColorU    int
	ColorV    int
	Accepted  bool
	Reason    string
}

type session struct {
	ID       int
	Remote   string
	Started  time.Time
	Ended    time.Time
	Rounds   int // planned
	Done     int // completed
	Status   string
	Err      string
	last     *zkp.Round
	log      []logEntry // newest first
	revealed [][]int    // [vertex][color] → times revealed
}

// Hub holds all sessions; safe for concurrent use.
type Hub struct {
	mu       sync.Mutex
	graph    *sudoku.Graph
	settings Settings
	sessions []*session
}

func NewHub(g *sudoku.Graph, s Settings) *Hub { return &Hub{graph: g, settings: s} }

func (h *Hub) Settings() Settings {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.settings
}

func (h *Hub) SetSettings(s Settings) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.settings = s
}

// Start registers a new session and returns its id.
func (h *Hub) Start(remote string, rounds int) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	rev := make([][]int, h.graph.NumVertices)
	for i := range rev {
		rev[i] = make([]int, h.graph.NumColors+1)
	}
	s := &session{ID: len(h.sessions) + 1, Remote: remote, Started: time.Now(),
		Rounds: rounds, Status: "running", revealed: rev}
	h.sessions = append(h.sessions, s)
	return s.ID
}

// Record adds one finished round.
func (h *Hub) Record(id int, r zkp.Round) {
	h.mu.Lock()
	defer h.mu.Unlock()
	s := h.get(id)
	if s == nil {
		return
	}
	s.Done = r.Index + 1
	s.last = &r
	e := logEntry{Index: r.Index, Accepted: r.Accepted, Reason: r.Reason}
	if r.Opening.U.Salt != nil { // challenge was answered
		e.EdgeIndex, e.Edge = r.Challenge, h.graph.Edges[r.Challenge]
		e.ColorU, e.ColorV = r.Opening.U.Color, r.Opening.V.Color
		for _, o := range []zkp.Opening{r.Opening.U, r.Opening.V} {
			if o.Color >= 1 && o.Color <= h.graph.NumColors {
				s.revealed[o.Vertex][o.Color]++
			}
		}
	}
	s.log = append([]logEntry{e}, s.log...)
	if len(s.log) > logSize {
		s.log = s.log[:logSize]
	}
}

// Finish closes a session.
func (h *Hub) Finish(id int, res zkp.Result, err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	s := h.get(id)
	if s == nil {
		return
	}
	s.Ended = time.Now()
	switch {
	case err != nil:
		s.Status, s.Err = "error", err.Error()
	case res.Accepted:
		s.Status = "accepted"
	default:
		s.Status = "rejected"
	}
}

func (h *Hub) get(id int) *session {
	if id < 1 || id > len(h.sessions) {
		return nil
	}
	return h.sessions[id-1]
}
