package verifierui

import (
	"embed"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"strconv"
	"time"

	"sudokuzkp/web"
	"sudokuzkp/zkp"
)

//go:embed templates/*.html
var templateFS embed.FS

var tmpl = template.Must(template.ParseFS(templateFS, "templates/*.html"))

// Handler serves the dashboard.
func (h *Hub) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /static/", web.Static())
	mux.HandleFunc("GET /{$}", h.page)
	mux.HandleFunc("POST /puzzle", h.newPuzzle)
	mux.HandleFunc("POST /settings", h.saveSettings)
	mux.HandleFunc("GET /sessions", h.sessionsFragment)
	mux.HandleFunc("GET /session/{id}", h.sessionFragment)
	mux.HandleFunc("POST /session/{id}/select", h.selectVertex)
	mux.HandleFunc("POST /session/{id}/random", h.pickRandom)
	return mux
}

func render(w http.ResponseWriter, name string, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := tmpl.ExecuteTemplate(w, name, data); err != nil {
		log.Printf("render %s: %v", name, err)
	}
}

// ---- page, puzzle and settings ---------------------------------------

type puzzleView struct {
	Grid     string
	BoxSize  int
	Size     int
	Givens   int
	Vertices int
	Edges    int
	Settings settingsView // re-rendered out of band when the puzzle changes
}

type settingsView struct {
	Rounds     int
	DelayMS    int64
	Manual     bool
	CheatBound string
	Message    string
	OOB        bool
}

func (h *Hub) puzzleView() puzzleView {
	p, g := h.Puzzle()
	givens := 0
	for _, v := range p.Cells {
		if v != 0 {
			givens++
		}
	}
	return puzzleView{Grid: p.String(), BoxSize: p.BoxSize, Size: p.Size(), Givens: givens,
		Vertices: g.NumVertices, Edges: len(g.Edges), Settings: h.settingsView("")}
}

func (h *Hub) settingsView(msg string) settingsView {
	s := h.Settings()
	_, g := h.Puzzle()
	return settingsView{
		Rounds:     s.Rounds,
		DelayMS:    s.Delay.Milliseconds(),
		Manual:     s.Mode == ModeManual,
		CheatBound: fmt.Sprintf("%.3g", zkp.CheatProbability(len(g.Edges), s.Rounds)),
		Message:    msg,
	}
}

func (h *Hub) page(w http.ResponseWriter, _ *http.Request) {
	render(w, "page", h.puzzleView())
}

func (h *Hub) newPuzzle(w http.ResponseWriter, r *http.Request) {
	box, _ := strconv.Atoi(r.FormValue("box"))
	if box != 2 && box != 3 {
		box = 2
	}
	h.NewPuzzle(box)
	v := h.puzzleView()
	v.Settings.OOB = true
	render(w, "puzzle", v)
}

func (h *Hub) saveSettings(w http.ResponseWriter, r *http.Request) {
	rounds, err1 := strconv.Atoi(r.FormValue("rounds"))
	delay, err2 := strconv.Atoi(r.FormValue("delay"))
	mode := Mode(r.FormValue("mode"))
	msg := "Saved — applies to the next prover."
	if err1 != nil || err2 != nil || rounds < 1 || rounds > 1_000_000 || delay < 0 || delay > 10_000 ||
		(mode != ModeRandom && mode != ModeManual) {
		msg = "Rounds must be 1–1,000,000 and delay 0–10,000 ms."
	} else {
		h.SetSettings(Settings{Rounds: rounds, Delay: time.Duration(delay) * time.Millisecond, Mode: mode})
	}
	render(w, "settings", h.settingsView(msg))
}

// ---- sessions list ----------------------------------------------------

type sessionRow struct {
	ID       int
	Remote   string
	Status   string
	Done     int
	Rounds   int
	Awaiting bool
}

func (h *Hub) sessionsFragment(w http.ResponseWriter, _ *http.Request) {
	h.mu.Lock()
	rows := make([]sessionRow, 0, len(h.sessions))
	for i := len(h.sessions) - 1; i >= 0; i-- {
		s := h.sessions[i]
		rows = append(rows, sessionRow{s.ID, s.Remote, s.Status, s.Done, s.Rounds, s.awaiting})
	}
	h.mu.Unlock()
	render(w, "sessions", rows)
}

// ---- manual picking ---------------------------------------------------

func (h *Hub) selectVertex(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.Atoi(r.PathValue("id"))
	v, err := strconv.Atoi(r.FormValue("v"))
	if err == nil {
		h.Select(id, v)
	}
	h.sessionFragment(w, r)
}

func (h *Hub) pickRandom(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.Atoi(r.PathValue("id"))
	h.PickRandom(id)
	h.sessionFragment(w, r)
}

// ---- session detail ---------------------------------------------------

type cellView struct {
	Vertex    int
	Name      string
	Given     int  // public given value, 0 if empty
	Hit       bool // endpoint of the last challenged edge
	Color     int  // permuted color opened in the last round
	Bars      []barView
	BoxRight  bool
	BoxBottom bool
	Clickable bool // manual pick in progress
	Selected  bool // first endpoint chosen
	Candidate bool // neighbor of the selected vertex
	Anchor    bool
	Dim       bool // not selectable right now
	SelectURL string
}

type barView struct {
	Color int
	Pct   int
}

type commitView struct {
	Name   string
	Hash   string
	Opened bool
	Color  int
}

type logView struct {
	Index    int
	EdgeName string
	Kind     string
	ColorU   int
	ColorV   int
	Accepted bool
	Reason   string
	Answered bool
}

type sessionView struct {
	Empty        bool
	Follow       bool
	Poll         bool
	PollURL      string
	ID           int
	Remote       string
	Status       string
	Err          string
	Manual       bool
	Awaiting     bool
	PendingRound int
	SelectedName string
	Done         int
	Rounds       int
	Percent      int
	CheatBound   string
	Elapsed      string
	Size         int
	Cells        []cellView
	Anchors      []cellView
	EdgeText     string
	EdgeKind     string
	Reason       string
	Commitments  []commitView
	Log          []logView
}

// sessionFragment renders one session. /session/latest follows the newest
// session and always polls; a fixed id polls only while that session runs.
func (h *Hub) sessionFragment(w http.ResponseWriter, r *http.Request) {
	idStr := r.PathValue("id")
	follow := idStr == "latest" || r.FormValue("follow") == "1"
	h.mu.Lock()
	var s *session
	if idStr == "latest" {
		if n := len(h.sessions); n > 0 {
			s = h.sessions[n-1]
		}
	} else if id, err := strconv.Atoi(idStr); err == nil {
		s = h.get(id)
	}
	v := h.view(s, follow)
	h.mu.Unlock()
	version := web.Version(v)
	if web.NotModified(w, r, version) {
		return
	}
	v.PollURL += "?v=" + version
	render(w, "session", v)
}

// view builds the template data; caller holds h.mu.
func (h *Hub) view(s *session, follow bool) sessionView {
	v := sessionView{Follow: follow, Poll: follow, PollURL: "/session/latest"}
	if s == nil {
		v.Empty = true
		return v
	}
	g, p := s.graph, s.puzzle
	// Keep the last round's revealed colors on screen for RevealHold before
	// showing the edge picker for the next round.
	awaiting := s.awaiting && (s.last == nil || time.Since(s.Updated) >= web.RevealHold)
	if !follow {
		v.PollURL = fmt.Sprintf("/session/%d", s.ID)
	}
	v.ID, v.Remote, v.Status, v.Err, v.Manual = s.ID, s.Remote, s.Status, s.Err, s.Manual
	v.Poll = follow || s.Status == "running"
	v.Awaiting, v.PendingRound = awaiting, s.pendingRound+1
	v.Done, v.Rounds, v.Size = s.Done, s.Rounds, p.Size()
	if s.Rounds > 0 {
		v.Percent = 100 * s.Done / s.Rounds
	}
	v.CheatBound = fmt.Sprintf("%.3g", zkp.CheatProbability(len(g.Edges), s.Done))
	end := s.Ended
	if end.IsZero() {
		end = s.Updated // not time.Now(): the view must only change when the session does
	}
	if !end.IsZero() {
		v.Elapsed = end.Sub(s.Started).Round(time.Millisecond).String()
	}

	hit := map[int]int{} // vertex → opened color
	candidates := map[int]bool{}
	commitments := []zkp.Commitment(nil)
	if awaiting {
		commitments = s.pending
		if s.selected >= 0 {
			v.SelectedName = g.VertexName(s.selected)
			for _, e := range g.Edges {
				if e.U == s.selected {
					candidates[e.V] = true
				} else if e.V == s.selected {
					candidates[e.U] = true
				}
			}
		}
	} else if r := s.last; r != nil {
		commitments = r.Commitments
		v.Reason = r.Reason
		if r.Opening.U.Salt != nil {
			e := g.Edges[r.Challenge]
			v.EdgeText = fmt.Sprintf("edge %d: %s – %s", r.Challenge, g.VertexName(e.U), g.VertexName(e.V))
			v.EdgeKind = string(e.Kind)
			hit[r.Opening.U.Vertex] = r.Opening.U.Color
			hit[r.Opening.V.Vertex] = r.Opening.V.Color
		}
	}
	for vert, c := range commitments {
		col, opened := hit[vert]
		hash := c.String()
		v.Commitments = append(v.Commitments, commitView{
			Name: g.VertexName(vert), Hash: hash[:8] + "…" + hash[len(hash)-4:], Opened: opened, Color: col,
		})
	}

	cell := func(vert int) cellView {
		selected := awaiting && s.selected == vert
		c := cellView{Vertex: vert, Name: g.VertexName(vert), Selected: selected,
			Candidate: candidates[vert], Anchor: g.IsAnchor(vert)}
		if awaiting {
			// Before the first click every vertex can start an edge; after it,
			// only the selected vertex (to deselect) and its neighbors respond.
			c.Clickable = s.selected == -1 || selected || candidates[vert]
			c.Dim = !c.Clickable
		}
		if c.Clickable {
			c.SelectURL = fmt.Sprintf("/session/%d/select?v=%d", s.ID, vert)
			if follow {
				c.SelectURL += "&follow=1"
			}
		}
		c.Color, c.Hit = hit[vert]
		total := 0
		for _, n := range s.revealed[vert] {
			total += n
		}
		for col := 1; col <= g.NumColors; col++ {
			pct := 0
			if total > 0 {
				pct = 100 * s.revealed[vert][col] / total
			}
			c.Bars = append(c.Bars, barView{Color: col, Pct: pct})
		}
		return c
	}
	for i := 0; i < p.NumCells(); i++ {
		c := cell(i)
		c.Given = p.Cells[i]
		c.BoxRight = (p.Col(i)+1)%p.BoxSize == 0 && p.Col(i) < p.Size()-1
		c.BoxBottom = (p.Row(i)+1)%p.BoxSize == 0 && p.Row(i) < p.Size()-1
		v.Cells = append(v.Cells, c)
	}
	for val := 1; val <= g.NumColors; val++ {
		c := cell(g.AnchorVertex(val))
		c.Given = val
		v.Anchors = append(v.Anchors, c)
	}

	for _, e := range s.log {
		lv := logView{Index: e.Index + 1, Accepted: e.Accepted, Reason: e.Reason, Answered: e.Edge.Kind != ""}
		if lv.Answered {
			lv.EdgeName = g.VertexName(e.Edge.U) + " – " + g.VertexName(e.Edge.V)
			lv.Kind = string(e.Edge.Kind)
			lv.ColorU, lv.ColorV = e.ColorU, e.ColorV
		}
		v.Log = append(v.Log, lv)
	}
	return v
}
