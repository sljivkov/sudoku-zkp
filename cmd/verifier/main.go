// Command verifier publishes a sudoku puzzle on a TCP port and checks a
// zero-knowledge proof from every prover that connects. It never learns the
// solution — only two permuted colors per round. A live dashboard is served
// over HTTP.
//
//	go run ./cmd/verifier -rounds 30 -delay 500ms   # then open http://localhost:8080
package main

import (
	"flag"
	"fmt"
	"log"
	"math"
	"net"
	"net/http"
	"time"

	"sudokuzkp/sudoku"
	"sudokuzkp/ui"
	"sudokuzkp/wire"
	"sudokuzkp/zkp"
)

func main() {
	addr := flag.String("listen", "localhost:9000", "TCP address provers connect to")
	httpAddr := flag.String("http", "localhost:8080", "dashboard address (empty to disable)")
	box := flag.Int("box", 2, "box size: 2 for 4×4, 3 for 9×9")
	puzzleStr := flag.String("puzzle", sudoku.Example4Puzzle, "puzzle, '.' for empty, '/' between rows")
	eps := flag.Float64("eps", math.Ldexp(1, -40), "target soundness error (sets rounds when -rounds is 0)")
	rounds := flag.Int("rounds", 0, "rounds per proof (0 = derive from -eps); changeable in the dashboard")
	verbose := flag.Bool("v", false, "print every round")
	delay := flag.Duration("delay", 0, "pause after each round (for live demos); changeable in the dashboard")
	timeout := flag.Duration("timeout", 30*time.Minute, "max duration of one proof session")
	flag.Parse()

	puzzle, err := sudoku.Parse(*box, *puzzleStr)
	if err != nil {
		log.Fatal(err)
	}
	g := sudoku.BuildGraph(puzzle)
	k := *rounds
	if k == 0 {
		k = zkp.RoundsFor(len(g.Edges), *eps)
	}
	hub := ui.NewHub(g, ui.Settings{Rounds: k, Delay: *delay})

	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("[verifier] puzzle:\n%s\n", puzzle)
	fmt.Printf("[verifier] graph %d vertices, %d edges; %d rounds per proof (cheat bound %.3g)\n",
		g.NumVertices, len(g.Edges), k, zkp.CheatProbability(len(g.Edges), k))
	fmt.Printf("[verifier] provers connect to %s\n", ln.Addr())

	if *httpAddr != "" {
		go func() {
			fmt.Printf("[verifier] dashboard on http://%s\n", *httpAddr)
			log.Fatal(http.ListenAndServe(*httpAddr, hub.Handler()))
		}()
	}

	for {
		c, err := ln.Accept()
		if err != nil {
			log.Fatal(err)
		}
		go serve(c, puzzle, g, hub, *verbose, *timeout)
	}
}

func serve(c net.Conn, puzzle *sudoku.Puzzle, g *sudoku.Graph, hub *ui.Hub, verbose bool, timeout time.Duration) {
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(timeout))
	who := c.RemoteAddr().String()
	set := hub.Settings()
	id := hub.Start(who, set.Rounds)
	fmt.Printf("[verifier] %s connected (session #%d, %d rounds)\n", who, id, set.Rounds)

	start := time.Now()
	res, err := wire.Verify(c, puzzle, set.Rounds, func(r zkp.Round) {
		hub.Record(id, r)
		if verbose || !r.Accepted {
			printRound(g, r)
		}
		time.Sleep(set.Delay)
	})
	hub.Finish(id, res, err)
	switch {
	case err != nil:
		fmt.Printf("[verifier] %s: session error after %d rounds: %v\n", who, res.RoundsRun, err)
	case res.Accepted:
		fmt.Printf("[verifier] %s: ACCEPTED — %d rounds in %v. Convinced the prover knows a solution; learned nothing about it.\n",
			who, res.RoundsRun, time.Since(start).Round(time.Millisecond))
	default:
		fmt.Printf("[verifier] %s: REJECTED in round %d\n", who, res.FailedRound)
	}
}

func printRound(g *sudoku.Graph, r zkp.Round) {
	if r.Opening.U.Salt == nil { // aborted before challenge
		fmt.Printf("[verifier] round %d: bad commitments: %s\n", r.Index, r.Reason)
		return
	}
	e := g.Edges[r.Challenge]
	status := "✓ colors differ"
	if !r.Accepted {
		status = "✗ " + r.Reason
	}
	fmt.Printf("[verifier] round %4d: got %d commitments, challenge edge %-3d %-8s–%-8s (%s) → opened %d / %d  %s\n",
		r.Index, len(r.Commitments), r.Challenge, g.VertexName(e.U), g.VertexName(e.V), e.Kind,
		r.Opening.U.Color, r.Opening.V.Color, status)
}
