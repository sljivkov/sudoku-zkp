package web

import (
	"fmt"
	"math"
	"sync"

	"sudokuzkp/sudoku"
)

// Layout places a puzzle graph on a plane: cell vertices where the cells are,
// anchors in a row underneath, and every edge as the flattest quadratic curve
// that does not run through another vertex (adjacent cells get straight lines,
// longer row/column edges arc around the cells in between).
type Layout struct {
	W, H, R float64
	Pos     []Point
	Paths   []string // SVG path per edge
	Boxes   []Rect
	Labels  []Label // column letters and row numbers
}

type Label struct {
	X, Y float64
	Text string
}

type Point struct{ X, Y float64 }
type Rect struct{ X, Y, W, H float64 }

var (
	layoutMu    sync.Mutex
	layoutCache = map[*sudoku.Graph]*Layout{}
)

// LayoutFor returns the (cached) layout of g.
func LayoutFor(g *sudoku.Graph) *Layout {
	layoutMu.Lock()
	defer layoutMu.Unlock()
	if l, ok := layoutCache[g]; ok {
		return l
	}
	l := newLayout(g)
	layoutCache[g] = l
	return l
}

func newLayout(g *sudoku.Graph) *Layout {
	p := g.Puzzle
	n := float64(p.Size())
	s := 104.0 // cell spacing
	if p.Size() > 4 {
		s = 58
	}
	m := 0.32 * s // margin for the column letters and row numbers
	l := &Layout{W: m + n*s, H: m + n*s + 1.4*s, R: 0.3 * s}
	l.Pos = make([]Point, g.NumVertices)
	for i := 0; i < p.NumCells(); i++ {
		l.Pos[i] = Point{m + (float64(p.Col(i))+.5)*s, m + (float64(p.Row(i))+.5)*s}
	}
	for val := 1; val <= g.NumColors; val++ {
		l.Pos[g.AnchorVertex(val)] = Point{m + (float64(val)-.5)*s, m + n*s + 0.85*s}
	}
	for i := 0; i < p.Size(); i++ {
		c := m + (float64(i)+.5)*s
		l.Labels = append(l.Labels,
			Label{c, m / 2, sudoku.ColumnName(i)},
			Label{m / 2, c, fmt.Sprint(i + 1)})
	}
	b := float64(p.BoxSize) * s
	for r := 0; r < p.BoxSize; r++ {
		for c := 0; c < p.BoxSize; c++ {
			l.Boxes = append(l.Boxes, Rect{m + float64(c)*b + 3, m + float64(r)*b + 3, b - 6, b - 6})
		}
	}
	for _, e := range g.Edges {
		l.Paths = append(l.Paths, l.route(e.U, e.V, s))
	}
	return l
}

// route returns an SVG path from u to v, bent just enough to clear every
// other vertex by a small margin.
func (l *Layout) route(u, v int, s float64) string {
	a, b := l.Pos[u], l.Pos[v]
	dx, dy := b.X-a.X, b.Y-a.Y
	d := math.Hypot(dx, dy)
	px, py := dy/d, -dx/d // unit perpendicular
	mid := Point{(a.X + b.X) / 2, (a.Y + b.Y) / 2}
	clear := l.R + 0.08*s
	for _, k := range []float64{0, .35, -.35, .55, -.55, .75, -.75, .95, -.95, 1.15, -1.15} {
		c := Point{mid.X + px*k*s, mid.Y + py*k*s}
		if l.clears(a, c, b, u, v, clear) {
			return curve(a, c, b, k == 0)
		}
	}
	return curve(a, Point{mid.X + px*.95*s, mid.Y + py*.95*s}, b, false)
}

func (l *Layout) clears(a, c, b Point, u, v int, clear float64) bool {
	for t := 0.05; t < 1; t += 0.05 {
		// quadratic Bézier point
		x := (1-t)*(1-t)*a.X + 2*(1-t)*t*c.X + t*t*b.X
		y := (1-t)*(1-t)*a.Y + 2*(1-t)*t*c.Y + t*t*b.Y
		for w, q := range l.Pos {
			if w != u && w != v && math.Hypot(x-q.X, y-q.Y) < clear {
				return false
			}
		}
	}
	return true
}

func curve(a, c, b Point, straight bool) string {
	if straight {
		return fmt.Sprintf("M%.1f %.1fL%.1f %.1f", a.X, a.Y, b.X, b.Y)
	}
	return fmt.Sprintf("M%.1f %.1fQ%.1f %.1f %.1f %.1f", a.X, a.Y, c.X, c.Y, b.X, b.Y)
}

// GraphView is what the shared "graph" template draws.
type GraphView struct {
	W, H     float64
	Boxes    []Rect
	Labels   []Label
	Edges    []EdgeView
	Vertices []VertexView
	Revealed bool // fade vertices that are not part of the revealed edge
}

type EdgeView struct {
	D     string
	Class string
	// Set on edges that can be clicked to challenge them; hovering shows a
	// ring around both endpoints.
	ClickURL string
	Title    string
	U, V     Point
	RingR    float64
}

type VertexView struct {
	X, Y, R  float64
	Fill     int // color index, 0 = unfilled
	Label    string
	Class    string // extra classes: given, anchor, hit, selected, candidate, dim, pickable
	Title    string
	ClickURL string
}

// NewGraphView starts a view of g with the given layout; callers add edges and
// vertices with their own styling.
func NewGraphView(l *Layout) GraphView {
	return GraphView{W: l.W, H: l.H, Boxes: l.Boxes, Labels: l.Labels}
}

// GraphTemplate draws a GraphView as inline SVG. Parse it into a page's
// template set and call {{template "graph" .Graph}}.
const GraphTemplate = `{{define "graph"}}
<svg class="graph{{if .Revealed}} revealed{{end}}" viewBox="0 0 {{.W}} {{.H}}" style="max-width: {{.W}}px" role="img" aria-label="puzzle graph">
  {{range .Boxes}}<rect class="box" x="{{.X}}" y="{{.Y}}" width="{{.W}}" height="{{.H}}" rx="10"/>{{end}}
  {{range .Labels}}<text class="axis" x="{{.X}}" y="{{.Y}}">{{.Text}}</text>{{end}}
  {{range .Edges}}{{if .ClickURL}}
  <g class="ep" hx-post="{{.ClickURL}}" hx-target="#detail" hx-swap="outerHTML">
    <title>{{.Title}}</title>
    <path class="{{.Class}}" d="{{.D}}"/>
    <path class="hitline" d="{{.D}}"/>
    <circle class="ring" cx="{{.U.X}}" cy="{{.U.Y}}" r="{{.RingR}}"/><circle class="ring" cx="{{.V.X}}" cy="{{.V.Y}}" r="{{.RingR}}"/>
  </g>{{else}}<path class="{{.Class}}" d="{{.D}}"/>{{end}}{{end}}
  {{range .Vertices}}
  <g class="v{{.Class}}"{{if .ClickURL}} hx-post="{{.ClickURL}}" hx-target="#detail" hx-swap="outerHTML"{{end}}>
    <title>{{.Title}}</title>
    <circle cx="{{.X}}" cy="{{.Y}}" r="{{.R}}"{{if .Fill}} style="fill: var(--c{{.Fill}})"{{end}}/>
    {{if .Label}}<text x="{{.X}}" y="{{.Y}}" font-size="{{.R}}">{{.Label}}</text>{{end}}
  </g>
  {{end}}
</svg>
{{end}}`
