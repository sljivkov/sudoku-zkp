package ui

import (
	"embed"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"strconv"
	"time"

	"sudokuzkp/zkp"
)

//go:embed templates/*.html
var templateFS embed.FS

//go:embed static
var staticFS embed.FS

var tmpl = template.Must(template.ParseFS(templateFS, "templates/*.html"))

// Handler serves the dashboard.
func (h *Hub) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /static/", http.FileServerFS(staticFS))
	mux.HandleFunc("GET /{$}", h.page)
	mux.HandleFunc("GET /sessions", h.sessionsFragment)
	mux.HandleFunc("GET /session/{id}", h.sessionFragment)
	mux.HandleFunc("POST /settings", h.saveSettings)
	return mux
}

func render(w http.ResponseWriter, name string, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := tmpl.ExecuteTemplate(w, name, data); err != nil {
		log.Printf("render %s: %v", name, err)
	}
}

// ---- page -------------------------------------------------------------

type pageView struct {
	Puzzle   string
	Size     int
	Vertices int
	Edges    int
	Settings settingsView
}

func (h *Hub) page(w http.ResponseWriter, _ *http.Request) {
	render(w, "page", pageView{
		Puzzle:   h.graph.Puzzle.String(),
		Size:     h.graph.Puzzle.Size(),
		Vertices: h.graph.NumVertices,
		Edges:    len(h.graph.Edges),
		Settings: h.settingsView(""),
	})
}

// ---- settings ---------------------------------------------------------

type settingsView struct {
	Rounds     int
	DelayMS    int64
	CheatBound string
	Message    string
}

func (h *Hub) settingsView(msg string) settingsView {
	s := h.Settings()
	return settingsView{
		Rounds:     s.Rounds,
		DelayMS:    s.Delay.Milliseconds(),
		CheatBound: fmt.Sprintf("%.3g", zkp.CheatProbability(len(h.graph.Edges), s.Rounds)),
		Message:    msg,
	}
}

func (h *Hub) saveSettings(w http.ResponseWriter, r *http.Request) {
	rounds, err1 := strconv.Atoi(r.FormValue("rounds"))
	delay, err2 := strconv.Atoi(r.FormValue("delay"))
	msg := "Saved — applies to the next prover."
	if err1 != nil || err2 != nil || rounds < 1 || rounds > 1_000_000 || delay < 0 || delay > 10_000 {
		msg = "Rounds must be 1–1,000,000 and delay 0–10,000 ms."
	} else {
		h.SetSettings(Settings{Rounds: rounds, Delay: time.Duration(delay) * time.Millisecond})
	}
	render(w, "settings", h.settingsView(msg))
}

// ---- sessions list ----------------------------------------------------

type sessionRow struct {
	ID     int
	Remote string
	Status string
	Done   int
	Rounds int
}

func (h *Hub) sessionsFragment(w http.ResponseWriter, _ *http.Request) {
	h.mu.Lock()
	rows := make([]sessionRow, 0, len(h.sessions))
	for i := len(h.sessions) - 1; i >= 0; i-- {
		s := h.sessions[i]
		rows = append(rows, sessionRow{s.ID, s.Remote, s.Status, s.Done, s.Rounds})
	}
	h.mu.Unlock()
	render(w, "sessions", rows)
}

// ---- session detail ---------------------------------------------------

type cellView struct {
	Name      string
	Given     int  // public given value, 0 if empty
	Hit       bool // endpoint of the last challenged edge
	Color     int  // permuted color opened in the last round
	Bars      []barView
	BoxRight  bool
	BoxBottom bool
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
	Empty       bool
	Follow      bool
	Poll        bool
	PollURL     string
	ID          int
	Remote      string
	Status      string
	Err         string
	Done        int
	Rounds      int
	Percent     int
	CheatBound  string
	Elapsed     string
	Size        int
	Cells       []cellView
	Anchors     []cellView
	EdgeText    string
	EdgeKind    string
	Reason      string
	Commitments []commitView
	Log         []logView
}

// sessionFragment renders one session. /session/latest follows the newest
// session and always polls; a fixed id polls only while that session runs.
func (h *Hub) sessionFragment(w http.ResponseWriter, r *http.Request) {
	idStr := r.PathValue("id")
	h.mu.Lock()
	follow := idStr == "latest"
	var s *session
	if follow {
		if n := len(h.sessions); n > 0 {
			s = h.sessions[n-1]
		}
	} else if id, err := strconv.Atoi(idStr); err == nil {
		s = h.get(id)
	}
	v := h.view(s, follow)
	h.mu.Unlock()
	render(w, "session", v)
}

// view builds the template data; caller holds h.mu.
func (h *Hub) view(s *session, follow bool) sessionView {
	v := sessionView{Follow: follow, Poll: follow, PollURL: "/session/latest", Size: h.graph.Puzzle.Size()}
	if s == nil {
		v.Empty = true
		return v
	}
	if !follow {
		v.PollURL = fmt.Sprintf("/session/%d", s.ID)
	}
	v.ID, v.Remote, v.Status, v.Err = s.ID, s.Remote, s.Status, s.Err
	v.Poll = follow || s.Status == "running"
	v.Done, v.Rounds = s.Done, s.Rounds
	if s.Rounds > 0 {
		v.Percent = 100 * s.Done / s.Rounds
	}
	v.CheatBound = fmt.Sprintf("%.3g", zkp.CheatProbability(len(h.graph.Edges), s.Done))
	end := s.Ended
	if end.IsZero() {
		end = time.Now()
	}
	v.Elapsed = end.Sub(s.Started).Round(time.Millisecond).String()

	hit := map[int]int{} // vertex → opened color
	if r := s.last; r != nil {
		v.Reason = r.Reason
		if r.Opening.U.Salt != nil {
			e := h.graph.Edges[r.Challenge]
			v.EdgeText = fmt.Sprintf("edge %d: %s – %s", r.Challenge, h.graph.VertexName(e.U), h.graph.VertexName(e.V))
			v.EdgeKind = string(e.Kind)
			hit[r.Opening.U.Vertex] = r.Opening.U.Color
			hit[r.Opening.V.Vertex] = r.Opening.V.Color
		}
		for vert, c := range r.Commitments {
			col, opened := hit[vert]
			hash := c.String()
			v.Commitments = append(v.Commitments, commitView{
				Name: h.graph.VertexName(vert), Hash: hash[:8] + "…" + hash[len(hash)-4:],
				Opened: opened, Color: col,
			})
		}
	}

	p := h.graph.Puzzle
	cell := func(vert int) cellView {
		c := cellView{Name: h.graph.VertexName(vert)}
		c.Color, c.Hit = hit[vert]
		total := 0
		for _, n := range s.revealed[vert] {
			total += n
		}
		for col := 1; col <= h.graph.NumColors; col++ {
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
	for val := 1; val <= h.graph.NumColors; val++ {
		c := cell(h.graph.AnchorVertex(val))
		c.Given = val
		v.Anchors = append(v.Anchors, c)
	}

	for _, e := range s.log {
		lv := logView{Index: e.Index + 1, Accepted: e.Accepted, Reason: e.Reason, Answered: e.Edge.Kind != ""}
		if lv.Answered {
			lv.EdgeName = h.graph.VertexName(e.Edge.U) + " – " + h.graph.VertexName(e.Edge.V)
			lv.Kind = string(e.Edge.Kind)
			lv.ColorU, lv.ColorV = e.ColorU, e.ColorV
		}
		v.Log = append(v.Log, lv)
	}
	return v
}
