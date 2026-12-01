// Package verifierui is the verifier's web dashboard (Go + htmx). The TCP side
// reports every proof session to a Hub; the HTTP side renders snapshots of it
// and, in manual mode, lets a person pick each round's challenged edge.
package verifierui

import (
	"errors"
	"math/rand/v2"
	"sync"
	"time"

	"sudokuzkp/sudoku"
	"sudokuzkp/web"
	"sudokuzkp/zkp"
)

// Mode says who picks the challenged edge.
type Mode string

const (
	ModeRandom Mode = "random" // uniform random edge (what the soundness bound assumes)
	ModeManual Mode = "manual" // a person clicks an edge on the dashboard
)

// Settings apply to the next prover that connects.
type Settings struct {
	Rounds int
	Delay  time.Duration
	Mode   Mode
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
	ID      int
	Remote  string
	Started time.Time
	Updated time.Time // last recorded round
	Ended   time.Time
	Rounds  int // planned
	Done    int // completed
	Status  string
	Err     string
	Manual  bool
	puzzle  *sudoku.Puzzle
	graph   *sudoku.Graph
	last    *zkp.Round
	log     []logEntry // newest first

	// Manual challenge state.
	awaiting     bool
	pendingRound int
	pending      []zkp.Commitment
	selected     int // first clicked vertex, -1 if none
	picks        chan int
	picked       int // edge picked for pickedRound, until the round is recorded
	pickedRound  int
}

// showPicker reports whether the edge picker should be on screen: the prover
// has committed, and the previous round's revealed colors have been shown for
// web.RevealHold.
func (s *session) showPicker() bool {
	return s.awaiting && (s.last == nil || time.Since(s.Updated) >= web.RevealHold)
}

// opening returns the edge that was picked but whose opening has not been
// recorded yet, or -1. Until then the old round must not be shown as current.
func (s *session) opening() int {
	if s.picked >= 0 && !s.awaiting && s.Status == "running" && (s.last == nil || s.last.Index < s.pickedRound) {
		return s.picked
	}
	return -1
}

// Hub holds the current puzzle and all sessions; safe for concurrent use.
type Hub struct {
	mu       sync.Mutex
	puzzle   *sudoku.Puzzle
	graph    *sudoku.Graph
	settings Settings
	sessions []*session
}

func NewHub(p *sudoku.Puzzle, s Settings) *Hub {
	if s.Mode == "" {
		s.Mode = ModeRandom
	}
	return &Hub{puzzle: p, graph: sudoku.BuildGraph(p), settings: s}
}

// Puzzle returns the puzzle (and its graph) handed to the next prover.
func (h *Hub) Puzzle() (*sudoku.Puzzle, *sudoku.Graph) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.puzzle, h.graph
}

// NewPuzzle generates a fresh puzzle with a unique solution for future sessions.
func (h *Hub) NewPuzzle(boxSize int) {
	p, _ := sudoku.Generate(boxSize, rand.New(rand.NewPCG(rand.Uint64(), rand.Uint64())))
	g := sudoku.BuildGraph(p)
	h.mu.Lock()
	defer h.mu.Unlock()
	h.puzzle, h.graph = p, g
}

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
func (h *Hub) Start(remote string, p *sudoku.Puzzle, g *sudoku.Graph, set Settings) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	s := &session{ID: len(h.sessions) + 1, Remote: remote, Started: time.Now(), Rounds: set.Rounds,
		Status: "running", Manual: set.Mode == ModeManual, puzzle: p, graph: g,
		selected: -1, picks: make(chan int, 1), picked: -1}
	h.sessions = append(h.sessions, s)
	return s.ID
}

// Chooser returns the challenge picker for a manual session: it blocks until a
// person picks an edge on the dashboard, or timeout passes.
func (h *Hub) Chooser(id int, timeout time.Duration) func(int, []zkp.Commitment) (int, error) {
	return func(round int, cs []zkp.Commitment) (int, error) {
		h.mu.Lock()
		s := h.get(id)
		s.awaiting, s.pendingRound, s.pending, s.selected = true, round, cs, -1
		h.mu.Unlock()
		defer func() {
			h.mu.Lock()
			s.awaiting, s.pending, s.selected = false, nil, -1
			h.mu.Unlock()
		}()
		select {
		case e := <-s.picks:
			return e, nil
		case <-time.After(timeout):
			return 0, errors.New("no edge picked in time")
		}
	}
}

// Select handles a click on vertex v in a manual session: the first click
// selects a vertex, a click on one of its neighbors challenges that edge, and
// a second click on the selected vertex deselects it.
func (h *Hub) Select(id, v int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	s := h.get(id)
	if s == nil || !s.awaiting || v < 0 || v >= s.graph.NumVertices {
		return
	}
	switch {
	case s.selected == -1:
		s.selected = v
	case s.selected == v:
		s.selected = -1
	default:
		if e := edgeBetween(s.graph, s.selected, v); e >= 0 {
			s.pick(e)
		} // not a neighbor: ignore; click the selected vertex again to deselect
	}
}

// PickRandom challenges a uniformly random edge in a manual session.
// PickEdge challenges edge e directly (the person clicked the line).
func (h *Hub) PickEdge(id, e int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if s := h.get(id); s != nil && s.awaiting && e >= 0 && e < len(s.graph.Edges) {
		s.pick(e)
	}
}

func (h *Hub) PickRandom(id int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if s := h.get(id); s != nil && s.awaiting {
		s.pick(rand.N(len(s.graph.Edges)))
	}
}

func (s *session) pick(e int) {
	s.awaiting, s.selected = false, -1
	s.picked, s.pickedRound = e, s.pendingRound
	select {
	case s.picks <- e:
	default:
	}
}

func edgeBetween(g *sudoku.Graph, a, b int) int {
	if a > b {
		a, b = b, a
	}
	for i, e := range g.Edges {
		if e.U == a && e.V == b {
			return i
		}
	}
	return -1
}

// Record adds one finished round.
func (h *Hub) Record(id int, r zkp.Round) {
	h.mu.Lock()
	defer h.mu.Unlock()
	s := h.get(id)
	if s == nil {
		return
	}
	s.Done, s.Updated = r.Index+1, time.Now()
	s.last = &r
	e := logEntry{Index: r.Index, Accepted: r.Accepted, Reason: r.Reason}
	if r.Opening.U.Salt != nil { // challenge was answered
		e.EdgeIndex, e.Edge = r.Challenge, s.graph.Edges[r.Challenge]
		e.ColorU, e.ColorV = r.Opening.U.Color, r.Opening.V.Color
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
