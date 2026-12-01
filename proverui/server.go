package proverui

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
)

//go:embed templates/*.html
var templateFS embed.FS

var tmpl = template.Must(template.Must(template.New("").Funcs(web.Funcs).Parse(web.GraphTemplate)).ParseFS(templateFS, "templates/*.html"))

// Handler serves the prover page.
func (h *Hub) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /static/", web.Static())
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) { h.render(w, r, "page") })
	mux.HandleFunc("GET /state", func(w http.ResponseWriter, r *http.Request) { h.render(w, r, "state") })
	mux.HandleFunc("POST /submit", h.handleSubmit)
	mux.HandleFunc("POST /reconnect", func(w http.ResponseWriter, r *http.Request) {
		h.requestRetry()
		time.Sleep(200 * time.Millisecond) // usually enough to show "connecting" or the puzzle
		h.render(w, r, "state")
	})
	mux.HandleFunc("POST /autofill", func(w http.ResponseWriter, r *http.Request) {
		h.autofill()
		h.render(w, r, "state")
	})
	return mux
}

func (h *Hub) handleSubmit(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	p := h.puzzle
	h.mu.Unlock()
	if p == nil {
		h.render(w, r, "state")
		return
	}
	values := make([]int, p.NumCells())
	for i := range values {
		if p.Cells[i] != 0 {
			values[i] = p.Cells[i] // givens are fixed
		} else {
			values[i], _ = strconv.Atoi(r.FormValue(fmt.Sprintf("c%d", i)))
		}
	}
	h.submit(values)
	h.render(w, r, "state")
}

func (h *Hub) render(w http.ResponseWriter, r *http.Request, name string) {
	h.mu.Lock()
	v := h.view()
	h.mu.Unlock()
	version := web.Version(v)
	if name == "state" && web.NotModified(w, r, version) {
		return
	}
	v.PollURL = "/state?v=" + version
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := tmpl.ExecuteTemplate(w, name, v); err != nil {
		log.Printf("render %s: %v", name, err)
	}
}

// cellView is one cell of the solving form.
type cellView struct {
	Index     int
	Name      string // A1, B1, …
	Value     int
	Given     bool
	BoxRight  bool
	BoxBottom bool
}

type permView struct{ Value, Color int }

type logView struct {
	Index    int
	EdgeName string
	ColorU   int
	ColorV   int
	Accepted bool
	Reason   string
	Answered bool
}

type view struct {
	Phase        string
	Poll         bool
	PollURL      string
	VerifierAddr string
	Err          string
	FormErr      string
	Size         int
	Cells        []cellView // solving form
	ColNames     []string   // A, B, … above the solving form
	RowNames     []int      // 1, 2, … beside it
	Graph        web.GraphView
	Round        int
	Rounds       int
	Done         int
	Percent      int
	Waiting      bool
	Perm         []permView
	EdgeText     string
	Reason       string
	Elapsed      string
	Log          []logView
}

// view builds the template data; caller holds h.mu.
func (h *Hub) view() view {
	v := view{Phase: h.phase, VerifierAddr: h.verifierAddr, Err: h.err, FormErr: h.formErr}
	v.Poll = h.phase == PhaseConnecting || h.phase == PhaseProving
	if h.puzzle == nil {
		return v
	}
	p := h.puzzle
	v.Size = p.Size()
	box := func(i int) (bool, bool) {
		return (p.Col(i)+1)%p.BoxSize == 0 && p.Col(i) < p.Size()-1,
			(p.Row(i)+1)%p.BoxSize == 0 && p.Row(i) < p.Size()-1
	}

	if h.phase == PhaseSolving || h.grid == nil {
		for i := 0; i < p.Size(); i++ {
			v.ColNames = append(v.ColNames, sudoku.ColumnName(i))
			v.RowNames = append(v.RowNames, i+1)
		}
		for i := 0; i < p.NumCells(); i++ {
			c := cellView{Index: i, Name: fmt.Sprintf("%s%d", sudoku.ColumnName(p.Col(i)), p.Row(i)+1), Value: h.draft[i], Given: p.Cells[i] != 0}
			c.BoxRight, c.BoxBottom = box(i)
			v.Cells = append(v.Cells, c)
		}
		return v
	}

	g := h.graph
	// Right after a verdict the next round is already committed; keep showing
	// the finished round (its shuffle and revealed cells) for RevealHold.
	round, perm, waiting := h.round, h.perm, h.waiting
	if waiting && h.last != nil && time.Since(h.revealedAt) < web.RevealHold {
		round, perm, waiting = h.last.Index, h.lastPerm, false
	}
	v.Round, v.Rounds, v.Waiting = round+1, h.rounds, waiting
	if h.last != nil {
		v.Done = h.last.Index + 1
	}
	if h.rounds > 0 {
		v.Percent = 100 * v.Done / h.rounds
	}
	end := h.ended
	if end.IsZero() {
		end = h.updated // not time.Now(): the view must only change when the proof does
	}
	if !end.IsZero() {
		v.Elapsed = end.Sub(h.started).Round(time.Millisecond).String()
	}

	hit := map[int]bool{}
	if r := h.last; r != nil && !waiting && r.Opening.U.Salt != nil {
		hit[r.Opening.U.Vertex], hit[r.Opening.V.Vertex] = true, true
		e := g.Edges[r.Challenge]
		v.EdgeText = g.VertexName(e.U) + " – " + g.VertexName(e.V)
		v.Reason = web.Explain(r.Reason)
	} else if r != nil {
		v.Reason = web.Explain(r.Reason)
	}
	color := func(val int) int {
		if val >= 1 && val <= len(perm) {
			return perm[val-1]
		}
		return 0
	}
	v.Graph = graphView(h, hit, color)
	for val := 1; val <= g.NumColors; val++ {
		v.Perm = append(v.Perm, permView{Value: val, Color: color(val)})
	}
	for _, e := range h.log {
		lv := logView{Index: e.Index + 1, Accepted: e.Accepted, Reason: web.Explain(e.Reason), Answered: e.Answered,
			ColorU: e.ColorU, ColorV: e.ColorV}
		if e.Answered {
			lv.EdgeName = g.VertexName(e.Edge.U) + " – " + g.VertexName(e.Edge.V)
		}
		v.Log = append(v.Log, lv)
	}
	return v
}

// graphView draws the prover's graph: every vertex in its committed color with
// its real value, the revealed edge on top. Caller holds h.mu.
func graphView(h *Hub, hit map[int]bool, color func(int) int) web.GraphView {
	g, p := h.graph, h.puzzle
	l := web.LayoutFor(g)
	gv := web.NewGraphView(l)
	challenged := -1
	if r := h.last; r != nil && len(hit) > 0 {
		challenged = r.Challenge
	}
	var top []web.EdgeView
	for i, e := range g.Edges {
		switch {
		case i == challenged && !h.last.Accepted:
			top = append(top, web.EdgeView{D: l.Paths[i], Class: "e bad"})
		case i == challenged:
			top = append(top, web.EdgeView{D: l.Paths[i], Class: "e chal"})
		case e.Kind == "cell":
			gv.Edges = append(gv.Edges, web.EdgeView{D: l.Paths[i], Class: "e"})
		}
	}
	gv.Edges = append(gv.Edges, top...)
	for vert := 0; vert < g.NumVertices; vert++ {
		pt := l.Pos[vert]
		val := vert - p.NumCells() + 1 // anchors stand for their value
		class := " anchor"
		if !g.IsAnchor(vert) {
			val, class = h.grid.Cells[vert], ""
			if p.Cells[vert] != 0 {
				class = " given"
			}
		}
		vv := web.VertexView{X: pt.X, Y: pt.Y, R: l.R, Fill: color(val), Label: fmt.Sprint(val), Class: class + " filled",
			Title: fmt.Sprintf("%s: value %d, committed as %s", g.VertexName(vert), val, web.ColorName(color(val)))}
		if hit[vert] {
			vv.Class += " hit"
		}
		gv.Vertices = append(gv.Vertices, vv)
	}
	gv.Revealed = len(hit) > 0
	return gv
}
