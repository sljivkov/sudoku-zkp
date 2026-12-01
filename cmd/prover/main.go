// Command prover connects to a verifier, receives the puzzle, solves it itself
// and proves it knows the solution without revealing it.
//
//	go run ./cmd/prover -v                    # honest
//	go run ./cmd/prover -mode wrong-cell      # breaks a sudoku rule
//	go run ./cmd/prover -mode ignore-given    # valid grid, contradicts a given
package main

import (
	"flag"
	"fmt"
	"log"
	"net"
	"time"

	"sudokuzkp/sudoku"
	"sudokuzkp/wire"
	"sudokuzkp/zkp"
)

var strategies = map[string]wire.Solver{
	"honest":       sudoku.Solve,
	"wrong-cell":   wrongCell,
	"ignore-given": ignoreGiven,
}

func main() {
	addr := flag.String("addr", "localhost:9000", "verifier address")
	mode := flag.String("mode", "honest", "honest | wrong-cell | ignore-given")
	verbose := flag.Bool("v", false, "print every round")
	delay := flag.Duration("delay", 0, "pause after each round (for live demos)")
	flag.Parse()

	solve, ok := strategies[*mode]
	if !ok {
		log.Fatalf("unknown mode %q", *mode)
	}
	c, err := net.Dial("tcp", *addr)
	if err != nil {
		log.Fatal(err)
	}
	defer c.Close()

	var g *sudoku.Graph
	start := time.Now()
	res, err := wire.Prove(c, solve,
		func(s wire.Session) {
			g = s.Graph
			fmt.Printf("[prover] puzzle from verifier:\n%s\n", s.Puzzle)
			fmt.Printf("[prover] my grid (mode=%s) — stays on this machine:\n%s\n", *mode, s.Grid)
			fmt.Printf("[prover] verifier wants %d rounds\n", s.Rounds)
		},
		func(r zkp.Round) {
			if *verbose || !r.Accepted {
				printRound(g, r)
			}
			time.Sleep(*delay)
		})
	switch {
	case err != nil:
		log.Fatalf("[prover] session error after %d rounds: %v", res.RoundsRun, err)
	case res.Accepted:
		fmt.Printf("[prover] ACCEPTED after %d rounds in %v\n", res.RoundsRun, time.Since(start).Round(time.Millisecond))
	default:
		fmt.Printf("[prover] REJECTED in round %d\n", res.FailedRound)
	}
}

func printRound(g *sudoku.Graph, r zkp.Round) {
	if r.Opening.U.Salt == nil {
		fmt.Printf("[prover]   round %4d: aborted: %s\n", r.Index, r.Reason)
		return
	}
	u, v := r.Opening.U, r.Opening.V
	status := "✓"
	if !r.Accepted {
		status = "✗ " + r.Reason
	}
	fmt.Printf("[prover]   round %4d: committed %d shuffled colors, asked for edge %-3d → revealed %s=%d, %s=%d  %s\n",
		r.Index, len(r.Commitments), r.Challenge, g.VertexName(u.Vertex), u.Color, g.VertexName(v.Vertex), v.Color, status)
}

// wrongCell solves honestly, then changes the first non-given cell, breaking
// its row, column and box.
func wrongCell(p *sudoku.Puzzle) (*sudoku.Puzzle, error) {
	s, err := sudoku.Solve(p)
	if err != nil {
		return nil, err
	}
	for i, given := range p.Cells {
		if given == 0 {
			s.Cells[i] = s.Cells[i]%p.Size() + 1
			return s, nil
		}
	}
	return s, nil
}

// ignoreGiven returns a valid sudoku grid that contradicts exactly one given:
// it replaces a given with another value and solves that puzzle instead.
// Only edges between that cell and the anchors can expose it.
func ignoreGiven(p *sudoku.Puzzle) (*sudoku.Puzzle, error) {
	for i, given := range p.Cells {
		if given == 0 {
			continue
		}
		for v := 1; v <= p.Size(); v++ {
			if v == given {
				continue
			}
			q := p.Clone()
			q.Cells[i] = v
			if s, err := sudoku.Solve(q); err == nil {
				return s, nil
			}
		}
	}
	return nil, fmt.Errorf("no grid contradicts just one given")
}
