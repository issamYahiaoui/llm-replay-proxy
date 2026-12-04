package domain

import (
	"fmt"
	"sort"
	"strings"
)

// Miss is a replayed request that matched no tape.
type Miss struct {
	Method  string `json:"method"`
	Path    string `json:"path"`
	Scope   string `json:"scope,omitempty"`
	Nearest string `json:"nearest,omitempty"`
	Diff    string `json:"diff,omitempty"`
}

// Report summarises tape usage for one proxy run.
type Report struct {
	Mode     string         `json:"mode"`
	Dir      string         `json:"dir"`
	Used     map[string]int `json:"used"`
	Unused   []string       `json:"unused"`
	Missing  []Miss         `json:"missing"`
	Recorded []string       `json:"recorded"`
}

// OK reports whether the run had no unmatched requests.
func (r Report) OK() bool { return len(r.Missing) == 0 }

// Text renders the report for a terminal.
func (r Report) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "tape report: mode=%s dir=%s\n", r.Mode, r.Dir)
	used := make([]string, 0, len(r.Used))
	for name := range r.Used {
		used = append(used, name)
	}
	sort.Strings(used)
	section(&b, "recorded", len(r.Recorded), r.Recorded, nil)
	section(&b, "used", len(used), used, func(name string) string {
		return fmt.Sprintf("%s (%d hit%s)", name, r.Used[name], plural(r.Used[name]))
	})
	section(&b, "unused", len(r.Unused), r.Unused, nil)
	fmt.Fprintf(&b, "  missing   %d\n", len(r.Missing))
	for _, m := range r.Missing {
		fmt.Fprintf(&b, "    %s %s", m.Method, m.Path)
		if m.Scope != "" {
			fmt.Fprintf(&b, "  [scope %s]", m.Scope)
		}
		if m.Nearest != "" {
			fmt.Fprintf(&b, "  (nearest: %s)", m.Nearest)
		}
		b.WriteString("\n")
	}
	if r.OK() {
		b.WriteString("result: ok\n")
	} else {
		b.WriteString("result: FAILED, requests without a tape\n")
	}
	return b.String()
}

func section(b *strings.Builder, label string, n int, items []string, format func(string) string) {
	fmt.Fprintf(b, "  %-9s %d\n", label, n)
	for _, it := range items {
		if format != nil {
			it = format(it)
		}
		fmt.Fprintf(b, "    %s\n", it)
	}
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}
