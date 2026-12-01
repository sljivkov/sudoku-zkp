package verifierui

import (
	"embed"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"strconv"
	"time"

	"sudokuzkp/sudoku"
	"sudokuzkp/web"
	"sudokuzkp/zkp"
)

//go:embed templates/*.html
var templateFS embed.FS

var tmpl = template.Must(template.Must(template.New("").Funcs(web.Funcs).Parse(web.GraphTemplate)).ParseFS(templateFS, "templates/*.html"))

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
	mux.HandleFunc("POST /session/{id}/edge", h.pickEdge)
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
		rows = append(rows, sessionRow{s.ID, s.Remote, s.Status, s.Done, s.Rounds, s.showPicker()})
	}
	h.mu.Unlock()
	render(w, "sessions", rows)
}

// ---- manual picking ---------------------------------------------------

func (h *Hub) pickEdge(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.Atoi(r.PathValue("id"))
	e, err := strconv.Atoi(r.FormValue("e"))
	if err == nil {
		h.PickEdge(id, e)
	}
	h.sessionFragment(w, r)
}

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
	Graph        web.GraphView
	EdgeText     string
	EdgeKind     string
	Reason       string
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
	g := s.graph
	// Keep the last round's revealed colors on screen for RevealHold before
	// showing the edge picker for the next round.
	awaiting := s.showPicker()
	if !follow {
		v.PollURL = fmt.Sprintf("/session/%d", s.ID)
	}
	v.ID, v.Remote, v.Status, v.Err, v.Manual = s.ID, s.Remote, s.Status, s.Err, s.Manual
	v.Poll = follow || s.Status == "running"
	v.Awaiting, v.PendingRound = awaiting, s.pendingRound+1
	v.Done, v.Rounds = s.Done, s.Rounds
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
	} else if pe := s.opening(); pe >= 0 {
		// Picked, prover not answered yet: show the new edge, not the old reveal.
		e := g.Edges[pe]
		v.EdgeText = fmt.Sprintf("edge %d: %s – %s (opening…)", pe, g.VertexName(e.U), g.VertexName(e.V))
		v.EdgeKind = string(e.Kind)
	} else if r := s.last; r != nil {
		commitments = r.Commitments
		v.Reason = web.Explain(r.Reason)
		if r.Opening.U.Salt != nil {
			e := g.Edges[r.Challenge]
			v.EdgeText = fmt.Sprintf("edge %d: %s – %s", r.Challenge, g.VertexName(e.U), g.VertexName(e.V))
			v.EdgeKind = string(e.Kind)
			hit[r.Opening.U.Vertex] = r.Opening.U.Color
			hit[r.Opening.V.Vertex] = r.Opening.V.Color
		}
	}
	v.Graph = h.graphView(s, awaiting, follow, hit, candidates, commitments)

	for _, e := range s.log {
		lv := logView{Index: e.Index + 1, Accepted: e.Accepted, Reason: web.Explain(e.Reason), Answered: e.Edge.Kind != ""}
		if lv.Answered {
			lv.EdgeName = g.VertexName(e.Edge.U) + " – " + g.VertexName(e.Edge.V)
			lv.Kind = string(e.Edge.Kind)
			lv.ColorU, lv.ColorV = e.ColorU, e.ColorV
		}
		v.Log = append(v.Log, lv)
	}
	return v
}

// graphView draws the session's graph. Only cell–cell edges are drawn by
// default; edges to anchors appear when challenged or offered for picking.
// Caller holds h.mu.
func (h *Hub) graphView(s *session, awaiting, follow bool, hit map[int]int, candidates map[int]bool, commitments []zkp.Commitment) web.GraphView {
	g, p := s.graph, s.puzzle
	l := web.LayoutFor(g)
	gv := web.NewGraphView(l)

	challenged, rejected := -1, false
	if pe := s.opening(); pe >= 0 {
		challenged = pe
	} else if r := s.last; !awaiting && r != nil && r.Opening.U.Salt != nil {
		challenged, rejected = r.Challenge, !r.Accepted
	}
	// pickable makes an edge clickable: one click challenges it.
	pickable := func(ev web.EdgeView, i int, e sudoku.Edge) web.EdgeView {
		ev.ClickURL = fmt.Sprintf("/session/%d/edge?e=%d", s.ID, i)
		if follow {
			ev.ClickURL += "&follow=1"
		}
		ev.Title = fmt.Sprintf("challenge %s – %s (%s edge)", g.VertexName(e.U), g.VertexName(e.V), e.Kind)
		ev.U, ev.V, ev.RingR = l.Pos[e.U], l.Pos[e.V], l.R+7
		return ev
	}
	var top []web.EdgeView // drawn last, on top
	for i, e := range g.Edges {
		switch {
		case i == challenged && rejected:
			top = append(top, web.EdgeView{D: l.Paths[i], Class: "e bad"})
		case i == challenged:
			top = append(top, web.EdgeView{D: l.Paths[i], Class: "e chal"})
		case awaiting && s.selected >= 0 && (e.U == s.selected || e.V == s.selected):
			top = append(top, pickable(web.EdgeView{D: l.Paths[i], Class: "e cand"}, i, e))
		case awaiting && s.selected == -1 && e.Kind == "cell":
			gv.Edges = append(gv.Edges, pickable(web.EdgeView{D: l.Paths[i], Class: "e"}, i, e))
		case e.Kind == "cell":
			gv.Edges = append(gv.Edges, web.EdgeView{D: l.Paths[i], Class: "e"})
		}
	}
	gv.Edges = append(gv.Edges, top...)

	for vert := 0; vert < g.NumVertices; vert++ {
		pt := l.Pos[vert]
		vv := web.VertexView{X: pt.X, Y: pt.Y, R: l.R, Title: g.VertexName(vert)}
		if g.IsAnchor(vert) {
			vv.Label = fmt.Sprint(vert - p.NumCells() + 1)
			vv.Class += " anchor"
		} else if given := p.Cells[vert]; given != 0 {
			vv.Label = fmt.Sprint(given)
			vv.Class += " given"
		}
		if col, ok := hit[vert]; ok {
			vv.Fill = col
			vv.Class += " hit"
			vv.Title += ": opened " + web.ColorName(col)
		} else if vert < len(commitments) {
			vv.Title += ": hidden, commitment " + commitments[vert].String()[:16] + "…"
		}
		if awaiting {
			// Before the first click every vertex can start an edge; after it,
			// only the selected vertex (to deselect) and its neighbors respond.
			selected := s.selected == vert
			switch {
			case selected:
				vv.Class += " selected pickable"
			case candidates[vert]:
				vv.Class += " candidate pickable"
			case s.selected == -1:
				vv.Class += " pickable"
			default:
				vv.Class += " dim"
			}
			if s.selected == -1 || selected || candidates[vert] {
				vv.ClickURL = fmt.Sprintf("/session/%d/select?v=%d", s.ID, vert)
				if follow {
					vv.ClickURL += "&follow=1"
				}
			}
		}
		gv.Vertices = append(gv.Vertices, vv)
	}
	gv.Revealed = len(hit) > 0
	return gv
}
