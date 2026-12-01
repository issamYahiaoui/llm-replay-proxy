package domain

import (
	"fmt"
	"strings"
)

// Nearest returns the index of the candidate whose canonical form is closest
// to want, or -1 when there are no candidates. Closeness is the number of
// lines the two forms share (longest common subsequence); a different method
// and path line costs more than any body difference.
func Nearest(want string, candidates []string) int {
	best, bestScore := -1, -1
	wantLines := strings.Split(want, "\n")
	for i, c := range candidates {
		lines := strings.Split(c, "\n")
		score := lcsLength(wantLines, lines)
		if len(lines) > 0 && len(wantLines) > 0 && lines[0] == wantLines[0] {
			score += len(wantLines) + len(lines)
		}
		if score > bestScore {
			best, bestScore = i, score
		}
	}
	return best
}

// Diff renders a line diff from a to b, showing changed lines with up to
// context unchanged lines around each change. Lines only in a start with
// "-", lines only in b with "+".
func Diff(a, b string, context int) string {
	ops := diffOps(strings.Split(a, "\n"), strings.Split(b, "\n"))
	keep := make([]bool, len(ops))
	for i, op := range ops {
		if op.kind == ' ' {
			continue
		}
		for j := max(0, i-context); j <= min(len(ops)-1, i+context); j++ {
			keep[j] = true
		}
	}
	var out strings.Builder
	skipped := false
	for i, op := range ops {
		if !keep[i] {
			skipped = true
			continue
		}
		if skipped && out.Len() > 0 {
			out.WriteString("  ...\n")
		}
		skipped = false
		fmt.Fprintf(&out, "%c %s\n", op.kind, op.line)
	}
	return out.String()
}

type diffOp struct {
	kind byte
	line string
}

func lcsTable(a, b []string) [][]int {
	t := make([][]int, len(a)+1)
	for i := range t {
		t[i] = make([]int, len(b)+1)
	}
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if a[i] == b[j] {
				t[i][j] = t[i+1][j+1] + 1
			} else {
				t[i][j] = max(t[i+1][j], t[i][j+1])
			}
		}
	}
	return t
}

func lcsLength(a, b []string) int { return lcsTable(a, b)[0][0] }

func diffOps(a, b []string) []diffOp {
	t := lcsTable(a, b)
	var ops []diffOp
	i, j := 0, 0
	for i < len(a) && j < len(b) {
		switch {
		case a[i] == b[j]:
			ops = append(ops, diffOp{' ', a[i]})
			i++
			j++
		case t[i+1][j] >= t[i][j+1]:
			ops = append(ops, diffOp{'-', a[i]})
			i++
		default:
			ops = append(ops, diffOp{'+', b[j]})
			j++
		}
	}
	for ; i < len(a); i++ {
		ops = append(ops, diffOp{'-', a[i]})
	}
	for ; j < len(b); j++ {
		ops = append(ops, diffOp{'+', b[j]})
	}
	return ops
}
