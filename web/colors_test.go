package web

import "testing"

func TestExplain(t *testing.T) {
	for in, want := range map[string]string{
		"proof rejected: C4 and D4 share color 3":      "C4 and D4 are of the same color",
		"proof rejected: B2 has color 12, want 1..4":   "B2 has color 12, want 1..4",
		"proof rejected: opening of A1 does not match": "opening of A1 does not match",
		"": "",
	} {
		if got := Explain(in); got != want {
			t.Errorf("Explain(%q) = %q, want %q", in, got, want)
		}
	}
}
