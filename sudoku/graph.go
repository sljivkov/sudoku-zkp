package sudoku

import "fmt"

// EdgeKind says why an edge exists; useful for explaining and visualizing.
type EdgeKind string

const (
	// EdgeCell joins two cells that share a row, column or box.
	EdgeCell EdgeKind = "cell"
	// EdgeAnchor joins two anchor vertices (the anchors form a clique).
	EdgeAnchor EdgeKind = "anchor"
	// EdgeGiven joins a given cell to every anchor of a different value.
	EdgeGiven EdgeKind = "given"
)

// Edge is an undirected edge U–V with U < V.
type Edge struct {
	U    int      `json:"u"`
	V    int      `json:"v"`
	Kind EdgeKind `json:"kind"`
}

// Graph is the coloring instance for a puzzle.
//
// Vertices 0..NumCells-1 are cells. Vertices NumCells..NumCells+Size-1 are
// anchors: anchor k stands for value k+1. Anchors form a clique, so any proper
// coloring gives them distinct colors, and the color of anchor k *defines*
// value k+1. Each given cell is joined to the anchors of all other values, which
// forces it to share its anchor's color. Hence: the graph is properly
// Size-colorable ⇔ the puzzle has a solution.
type Graph struct {
	Puzzle      *Puzzle `json:"puzzle"`
	NumColors   int     `json:"numColors"`
	NumVertices int     `json:"numVertices"`
	Edges       []Edge  `json:"edges"`
}

// BuildGraph reduces a puzzle to a graph coloring instance.
func BuildGraph(p *Puzzle) *Graph {
	n, cells := p.Size(), p.NumCells()
	g := &Graph{Puzzle: p, NumColors: n, NumVertices: cells + n}
	for i := 0; i < cells; i++ {
		for j := i + 1; j < cells; j++ {
			if p.SameUnit(i, j) {
				g.Edges = append(g.Edges, Edge{U: i, V: j, Kind: EdgeCell})
			}
		}
	}
	for a := 1; a <= n; a++ {
		for b := a + 1; b <= n; b++ {
			g.Edges = append(g.Edges, Edge{U: g.AnchorVertex(a), V: g.AnchorVertex(b), Kind: EdgeAnchor})
		}
	}
	for i, given := range p.Cells {
		if given == 0 {
			continue
		}
		for val := 1; val <= n; val++ {
			if val != given {
				g.Edges = append(g.Edges, Edge{U: i, V: g.AnchorVertex(val), Kind: EdgeGiven})
			}
		}
	}
	return g
}

// AnchorVertex returns the vertex standing for value (1-based).
func (g *Graph) AnchorVertex(value int) int { return g.Puzzle.NumCells() + value - 1 }

// IsAnchor reports whether v is an anchor vertex.
func (g *Graph) IsAnchor(v int) bool { return v >= g.Puzzle.NumCells() }

// VertexName labels a vertex for humans: "C1" for cells (column letter, row
// number, like a spreadsheet), "anchor 2" for anchors.
func (g *Graph) VertexName(v int) string {
	if g.IsAnchor(v) {
		return fmt.Sprintf("anchor %d", v-g.Puzzle.NumCells()+1)
	}
	return fmt.Sprintf("%s%d", ColumnName(g.Puzzle.Col(v)), g.Puzzle.Row(v)+1)
}

// ColumnName is the letter of a 0-based column: A, B, C, …
func ColumnName(col int) string { return string(rune('A' + col)) }

// ColoringFromGrid turns a filled grid into a vertex coloring: cell colors are
// the grid values, anchor k gets color k+1. It does not validate the grid, so
// it can also build a cheating prover's coloring.
func (g *Graph) ColoringFromGrid(grid *Puzzle) ([]int, error) {
	if grid.BoxSize != g.Puzzle.BoxSize || len(grid.Cells) != g.Puzzle.NumCells() {
		return nil, fmt.Errorf("grid size does not match puzzle")
	}
	coloring := make([]int, g.NumVertices)
	copy(coloring, grid.Cells)
	for val := 1; val <= g.NumColors; val++ {
		coloring[g.AnchorVertex(val)] = val
	}
	return coloring, nil
}

// BadEdges returns the indexes of edges a coloring violates: endpoints with
// equal colors or a color outside 1..NumColors.
func (g *Graph) BadEdges(coloring []int) []int {
	var bad []int
	ok := func(c int) bool { return c >= 1 && c <= g.NumColors }
	for i, e := range g.Edges {
		cu, cv := coloring[e.U], coloring[e.V]
		if !ok(cu) || !ok(cv) || cu == cv {
			bad = append(bad, i)
		}
	}
	return bad
}
