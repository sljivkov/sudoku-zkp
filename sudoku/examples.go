package sudoku

// Example 4×4 instance used by the demo and tests.
//
//	puzzle      solution    ignores a given (cell 15 is 3, given is 1)
//	1 . | . 4   1 2 | 3 4   1 2 | 3 4
//	. 4 | . .   3 4 | 1 2   3 4 | 1 2
//	----+----   ----+----   ----+----
//	. . | 4 .   2 1 | 4 3   2 3 | 4 1
//	4 . | . 1   4 3 | 2 1   4 1 | 2 3
const (
	Example4Puzzle   = "1..4/.4../..4./4..1"
	Example4Solution = "1234/3412/2143/4321"
	// Example4WrongCell breaks sudoku rules: cell 1 changed 2→3.
	Example4WrongCell = "1334/3412/2143/4321"
	// Example4IgnoresGiven is a valid sudoku grid that contradicts a given.
	// Only anchor/given edges can catch it.
	Example4IgnoresGiven = "1234/3412/2341/4123"
)
