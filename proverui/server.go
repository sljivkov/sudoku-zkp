package proverui

import (
	"embed"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"strconv"
	"time"

	"sudokuzkp/web"
)

//go:embed templates/*.html
var templateFS embed.FS

var tmpl = template.Must(template.ParseFS(templateFS, "templates/*.html"))

// Handler serves the prover page.
func (h *Hub) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /static/", web.Static())
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) { h.render(w, "page") })
	mux.HandleFunc("GET /state", func(w http.ResponseWriter, r *http.Request) { h.render(w, "state") })
	mux.HandleFunc("POST /submit", h.handleSubmit)
	mux.HandleFunc("POST /autofill", func(w http.ResponseWriter, r *http.Request) {
		h.autofill()
		h.render(w, "state")
	})
	return mux
}

func (h *Hub) handleSubmit(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	p := h.puzzle
	h.mu.Unlock()
	if p == nil {
		h.render(w, "state")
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
	h.render(w, "state")
}

func (h *Hub) render(w http.ResponseWriter, name string) {
	h.mu.Lock()
	v := h.view()
	h.mu.Unlock()
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := tmpl.ExecuteTemplate(w, name, v); err != nil {
		log.Printf("render %s: %v", name, err)
	}
}

type cellView struct {
	Index     int
	Name      string
	Value     int // prover's real value (secret)
	Given     bool
	Color     int  // committed color this round = perm[value-1]
	Hit       bool // revealed to the verifier this round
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
	VerifierAddr string
	Err          string
	FormErr      string
	Size         int
	Cells        []cellView
	Anchors      []cellView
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
		for i := 0; i < p.NumCells(); i++ {
			c := cellView{Index: i, Value: h.draft[i], Given: p.Cells[i] != 0}
			c.BoxRight, c.BoxBottom = box(i)
			v.Cells = append(v.Cells, c)
		}
		return v
	}

	g := h.graph
	v.Round, v.Rounds, v.Waiting = h.round+1, h.rounds, h.waiting
	if h.last != nil {
		v.Done = h.last.Index + 1
	}
	if h.rounds > 0 {
		v.Percent = 100 * v.Done / h.rounds
	}
	end := h.ended
	if end.IsZero() {
		end = time.Now()
	}
	v.Elapsed = end.Sub(h.started).Round(time.Millisecond).String()

	hit := map[int]bool{}
	if r := h.last; r != nil && !h.waiting && r.Opening.U.Salt != nil {
		hit[r.Opening.U.Vertex], hit[r.Opening.V.Vertex] = true, true
		e := g.Edges[r.Challenge]
		v.EdgeText = g.VertexName(e.U) + " – " + g.VertexName(e.V)
		v.Reason = r.Reason
	} else if r != nil {
		v.Reason = r.Reason
	}
	color := func(val int) int {
		if val >= 1 && val <= len(h.perm) {
			return h.perm[val-1]
		}
		return 0
	}
	for i := 0; i < p.NumCells(); i++ {
		c := cellView{Index: i, Name: g.VertexName(i), Value: h.grid.Cells[i], Given: p.Cells[i] != 0,
			Color: color(h.grid.Cells[i]), Hit: hit[i]}
		c.BoxRight, c.BoxBottom = box(i)
		v.Cells = append(v.Cells, c)
	}
	for val := 1; val <= g.NumColors; val++ {
		a := g.AnchorVertex(val)
		v.Anchors = append(v.Anchors, cellView{Index: a, Name: g.VertexName(a), Value: val, Color: color(val), Hit: hit[a]})
		v.Perm = append(v.Perm, permView{Value: val, Color: color(val)})
	}
	for _, e := range h.log {
		lv := logView{Index: e.Index + 1, Accepted: e.Accepted, Reason: e.Reason, Answered: e.Answered,
			ColorU: e.ColorU, ColorV: e.ColorV}
		if e.Answered {
			lv.EdgeName = g.VertexName(e.Edge.U) + " – " + g.VertexName(e.Edge.V)
		}
		v.Log = append(v.Log, lv)
	}
	return v
}
