// Command demo runs the interactive sudoku ZKP between an in-process prover and
// verifier and prints the outcome.
//
//	go run ./cmd/demo                      # honest prover
//	go run ./cmd/demo -mode wrong-cell     # breaks a row/column/box rule
//	go run ./cmd/demo -mode ignore-given   # valid grid, contradicts a given
//	go run ./cmd/demo -v -rounds 5         # print each round
package main

import (
	"flag"
	"fmt"
	"math"
	"os"
	"time"

	"sudokuzkp/sudoku"
	"sudokuzkp/zkp"
)

func main() {
	mode := flag.String("mode", "honest", "prover: honest | wrong-cell | ignore-given")
	eps := flag.Float64("eps", math.Ldexp(1, -40), "target soundness error (sets rounds when -rounds is 0)")
	rounds := flag.Int("rounds", 0, "number of rounds (0 = derive from -eps)")
	verbose := flag.Bool("v", false, "print every round")
	flag.Parse()

	grids := map[string]string{
		"honest":       sudoku.Example4Solution,
		"wrong-cell":   sudoku.Example4WrongCell,
		"ignore-given": sudoku.Example4IgnoresGiven,
	}
	gridStr, ok := grids[*mode]
	if !ok {
		fmt.Fprintf(os.Stderr, "unknown mode %q\n", *mode)
		os.Exit(2)
	}

	puzzle := sudoku.MustParse(2, sudoku.Example4Puzzle)
	grid := sudoku.MustParse(2, gridStr)
	g := sudoku.BuildGraph(puzzle)
	coloring, err := g.ColoringFromGrid(grid)
	must(err)

	k := *rounds
	if k == 0 {
		k = zkp.RoundsFor(len(g.Edges), *eps)
	}

	fmt.Printf("Puzzle (public):\n%s\n", puzzle)
	fmt.Printf("Prover's grid (secret, mode=%s):\n%s\n", *mode, grid)
	fmt.Printf("Graph: %d vertices (%d cells + %d anchors), %d edges\n",
		g.NumVertices, puzzle.NumCells(), g.NumColors, len(g.Edges))
	bad := g.BadEdges(coloring)
	fmt.Printf("Bad edges in prover's coloring: %d → catch chance per round %.4f\n",
		len(bad), float64(len(bad))/float64(len(g.Edges)))
	fmt.Printf("Rounds: %d (cheat probability bound %.3g)\n\n", k, zkp.CheatProbability(len(g.Edges), k))

	p, err := zkp.NewProver(g, coloring)
	must(err)
	v := zkp.NewVerifier(g)

	var last zkp.Round
	start := time.Now()
	res, err := zkp.Run(p, v, k, func(r zkp.Round) {
		last = r
		if *verbose {
			e := g.Edges[r.Challenge]
			status := "ok"
			if !r.Accepted {
				status = "REJECT"
			}
			fmt.Printf("round %5d  edge %3d (%2d–%2d, %-6s) colors %d/%d  %s\n",
				r.Index, r.Challenge, e.U, e.V, e.Kind, r.Opening.U.Color, r.Opening.V.Color, status)
		}
	})
	must(err)
	elapsed := time.Since(start)

	if res.Accepted {
		fmt.Printf("ACCEPTED after %d rounds in %v (%.1f µs/round)\n",
			res.RoundsRun, elapsed, float64(elapsed.Microseconds())/float64(res.RoundsRun))
	} else {
		fmt.Printf("REJECTED in round %d: %s\n", res.FailedRound, last.Reason)
	}
}

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
