# Sudoku zero-knowledge proof

A prover convinces a verifier that it knows the solution to a sudoku puzzle
without revealing anything about that solution. The project is a Go
prototype of the interactive graph-coloring proof of Goldreich, Micali and
Wigderson (GMW). The sudoku, including its given cells, is first reduced to a
graph-coloring instance, and the GMW protocol then runs on that graph unchanged. It includes a live web interface for
both participants.

## How it works

1. **Sudoku as a graph.** Every cell is a vertex. An edge joins every pair of
   cells that share a row, column or box. A valid solution is exactly a
   coloring of this graph where no edge joins two cells of the same color
   (each value 1…n is a color).
2. **Givens.** One extra *anchor* vertex is added per value, and the anchors are
   all joined to each other. Each given cell is joined to the anchors of every
   *other* value. This forces the givens to keep their values, so the graph can
   be colored this way exactly when the puzzle can be solved.
3. **One round:**
   - The prover shuffles the colors with a fresh random permutation.
   - The prover commits to every vertex's color with `SHA-256(color ‖ 32-byte random salt)`.
   - The verifier challenges one edge.
   - The prover opens only that edge's two commitments.
   - The verifier checks that both openings match their commitments, that both
     colors are valid, and that the two colors differ.
4. **Repeat.** A cheating prover has at least one bad edge, so it is caught in
   each round with probability at least `1/|E|`. After `k` rounds it survives
   with probability at most `(1 − 1/|E|)^k`. Fresh shuffles and salts every
   round mean the opened colors reveal nothing.

For the example 4×4 puzzle the graph has 20 vertices and 80 edges, and
2,205 rounds bring the cheating bound down to 2⁻⁴⁰ ≈ 9·10⁻¹³.

## Requirements

Go 1.27 or newer. There are no other dependencies: htmx is vendored and
embedded in the binaries.

```
go test ./...
```

## Demo 1: single process, terminal only

Prover and verifier run in one process. This is the quickest way to see the
protocol.

```
go run ./cmd/demo                       # honest prover: ACCEPTED
go run ./cmd/demo -mode wrong-cell      # breaks a row/column/box rule: REJECTED
go run ./cmd/demo -mode ignore-given    # valid sudoku that contradicts a given: REJECTED
go run ./cmd/demo -v -rounds 10         # print every round
```

`ignore-given` breaks exactly one edge, between a cell and an anchor. It shows
why the anchors are needed: plain graph coloring would accept this grid.

## Demo 2: two processes with live dashboards

The verifier and prover are separate programs that talk over TCP (one JSON
message per line). Each side builds the graph from the puzzle itself.

**Terminal 1, verifier** (dashboard at http://localhost:8080):

```
go run ./cmd/verifier -rounds 30 -delay 500ms
```

**Terminal 2, prover** (solves the puzzle itself):

```
go run ./cmd/prover -v -delay 500ms
go run ./cmd/prover -mode wrong-cell      # or watch a cheater get caught
```

Both pages draw the puzzle as a graph: one circle per cell, placed where the
cell is, with a line for every pair of cells in the same row, column or box
(arcs bend around the cells in between). Cells are named like a spreadsheet:
column letter, then row number (`A1` is the top-left cell, `D4` the bottom-right
one of a 4×4). The anchors sit in a row underneath; edges to them are drawn only
when challenged or offered for picking. Hover a circle on the verifier page to
see its commitment.

On the verifier dashboard you can watch:

- each round's challenged edge on the graph;
- the commitments the verifier holds (only two are ever opened);
- the cheating bound shrinking round by round.

Without `-delay` all rounds finish in a fraction of a second, so use a delay
when presenting.

## Demo 3: you solve the puzzle, the verifier picks the edges

**Terminal 1, verifier.** Generates a fresh puzzle with a unique solution and
waits for a person to choose each challenge. Dashboard at http://localhost:8080.

```
go run ./cmd/verifier -generate -manual
```

**Terminal 2, prover.** Opens a page at http://localhost:8081 where you type
the solution.

```
go run ./cmd/prover -mode manual
```

Then:

1. On the **prover page**, fill in the grid (columns A, B, …, rows 1, 2, …)
   and press **Start the proof**.
   "Fill in the solution for me" is a shortcut. You can also submit a wrong
   grid on purpose.
2. On the **verifier page**, each round click a line to challenge that edge.
   Hovering a line highlights it and rings its two endpoints. Edges to anchors
   are hidden until you click a circle, which shows all of its edges (click
   one of them, or a highlighted neighbor). You can also press **Random edge**.
3. On the **prover page**, watch your committed colors, this round's secret
   shuffle (e.g. 1 → yellow, 2 → teal, …) and exactly which two cells were
   revealed.

Colors are named after how they look: red, teal, yellow, purple (then blue,
pink, green, brown and grey for 9×9). A rejection reads, for example,
"C4 and D4 are of the same color". The colors are only a shuffle of the values, so
"yellow" says nothing about which value a cell holds.

Start the verifier first: the prover connects as soon as it starts. If you
restart the verifier, the prover page shows a session error (for example
`broken pipe`). Press **Connect again** there. If the puzzle is unchanged, your
typed grid is kept. The same button starts a new proof after one has finished.

After each pick, both pages keep the two revealed colors on screen for 2
seconds (`web.RevealHold`) before the next round's picker appears.

The verifier dashboard can also generate a new 4×4 or 9×9 puzzle and switch
between random and manual challenges. Both changes apply to the next prover
that connects.

> **Note:** the soundness bound assumes the challenged edge is chosen uniformly
> at random. When a person picks edges, the prover still cannot predict the
> choice (it commits first), but the numeric bound no longer strictly applies.
> In manual mode the dashboard labels it "Bound if edges were random".

### Two machines

```
go run ./cmd/verifier -listen 0.0.0.0:9000 -http 0.0.0.0:8080 -generate -manual
go run ./cmd/prover -addr <verifier-ip>:9000 -mode manual
```

## Command-line flags

**`cmd/verifier`**

| Flag | Default | Meaning |
|---|---|---|
| `-listen` | `localhost:9000` | TCP address provers connect to |
| `-http` | `localhost:8080` | dashboard address (empty disables it) |
| `-box` | `2` | box size: 2 for 4×4, 3 for 9×9 |
| `-puzzle` | example 4×4 | puzzle text, `.` for empty, `/` between rows |
| `-generate` | off | start with a random puzzle instead of `-puzzle` |
| `-manual` | off | pick challenged edges by hand on the dashboard |
| `-rounds` | auto | rounds per proof (derived from `-eps`; 10 with `-manual`) |
| `-eps` | 2⁻⁴⁰ | target cheating bound used to derive `-rounds` |
| `-delay` | `0` | pause after each round |
| `-v` | off | print every round in the terminal |
| `-timeout` | `30m` | maximum length of one session |

**`cmd/prover`**

| Flag | Default | Meaning |
|---|---|---|
| `-addr` | `localhost:9000` | verifier address |
| `-mode` | `honest` | `honest`, `wrong-cell`, `ignore-given` or `manual` |
| `-ui` | `localhost:8081` | prover page address (`-mode manual`) |
| `-delay` | `0` | pause after each round |
| `-v` | off | print every round in the terminal |

**`cmd/demo`** takes `-mode`, `-rounds`, `-eps` and `-v` with the same meanings.

## Project layout

```
sudoku/       puzzles, parsing, solver, generator, reduction to graph coloring
zkp/          commitments, Prover, Verifier, single-process Run, soundness math
wire/         the protocol over a network connection (JSON messages)
verifierui/   verifier dashboard (Go html/template + htmx)
proverui/     prover page (Go html/template + htmx)
web/          shared graph layout, color names, static files (htmx, CSS)
cmd/demo      single-process demo
cmd/verifier  verifier server with dashboard
cmd/prover    prover client (automatic or manual)
```

## Network messages

```
verifier → prover    Hello       puzzle + number of rounds
prover   → verifier  Ready       prover has a grid (or gives up)
repeat for each round:
  prover   → verifier  Commit      one commitment per vertex
  verifier → prover    Challenge   edge index (or abort)
  prover   → verifier  Opening     color + salt for both endpoints
  verifier → prover    Verdict     accepted / rejected (stop)
```

## License

MIT, see [LICENSE](LICENSE). The vendored `web/static/htmx.min.js` is htmx 2.0.4
(BSD Zero-Clause License).
