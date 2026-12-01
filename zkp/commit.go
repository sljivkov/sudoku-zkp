// Package zkp implements an interactive zero-knowledge proof of a sudoku
// solution, following the GMW graph-coloring protocol:
//
//  1. Prover picks a fresh random permutation π of the colors and commits to
//     π(color(v)) for every vertex v with a salted hash.
//  2. Verifier challenges one uniformly random edge (u, v).
//  3. Prover opens the commitments of u and v only.
//  4. Verifier checks the openings match, the colors are in range and differ.
//
// Repeating k rounds drives a cheater's success probability down to
// (1 - 1/|E|)^k. Fresh π and salts every round are what keep the opened colors
// from leaking anything about the solution.
package zkp

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"math/big"
)

// SaltSize is the commitment randomness in bytes. With only a handful of colors,
// an unsalted hash would be inverted by trying every color, so the salt is what
// makes the commitment hiding.
const SaltSize = 32

const commitDomain = "sudoku-zkp/commit/v1"

// Commitment is SHA-256(domain ‖ color ‖ salt). Binding follows from collision
// resistance, hiding from the random salt (random-oracle model).
type Commitment [sha256.Size]byte

// Commit computes the commitment to a color under the given salt.
func Commit(color int, salt []byte) Commitment {
	h := sha256.New()
	h.Write([]byte(commitDomain))
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], uint64(int64(color)))
	h.Write(buf[:])
	h.Write(salt)
	var c Commitment
	copy(c[:], h.Sum(nil))
	return c
}

func (c Commitment) String() string { return hex.EncodeToString(c[:]) }

// MarshalText encodes the commitment as hex (for JSON / HTML).
func (c Commitment) MarshalText() ([]byte, error) { return []byte(c.String()), nil }

// UnmarshalText decodes a hex commitment.
func (c *Commitment) UnmarshalText(b []byte) error {
	raw, err := hex.DecodeString(string(b))
	if err != nil {
		return err
	}
	if len(raw) != len(c) {
		return fmt.Errorf("commitment has %d bytes, want %d", len(raw), len(c))
	}
	copy(c[:], raw)
	return nil
}

func newSalt() ([]byte, error) {
	s := make([]byte, SaltSize)
	_, err := rand.Read(s)
	return s, err
}

// randInt returns a uniform integer in [0, n) from crypto/rand.
func randInt(n int) (int, error) {
	x, err := rand.Int(rand.Reader, big.NewInt(int64(n)))
	if err != nil {
		return 0, err
	}
	return int(x.Int64()), nil
}

// randomPermutation returns perm where color c maps to perm[c-1] (1-based colors).
func randomPermutation(n int) ([]int, error) {
	perm := make([]int, n)
	for i := range perm {
		perm[i] = i + 1
	}
	for i := n - 1; i > 0; i-- { // Fisher–Yates
		j, err := randInt(i + 1)
		if err != nil {
			return nil, err
		}
		perm[i], perm[j] = perm[j], perm[i]
	}
	return perm, nil
}
