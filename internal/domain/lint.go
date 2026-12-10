package domain

import (
	"fmt"
	"sort"
	"strings"
)

// TapeFile is the raw content of one tape file. Name is the tape name: the
// path inside the tape directory without the extension, so a scoped tape is
// "scope/stem".
type TapeFile struct {
	Name string
	Data []byte
}

// ScopeOf returns the scope of a tape name: everything before the last "/".
func ScopeOf(name string) string {
	if i := strings.LastIndex(name, "/"); i >= 0 {
		return name[:i]
	}
	return ""
}

// FindingKind names what is wrong with a tape.
type FindingKind string

// The findings a lint run can report.
const (
	FindingInvalid   FindingKind = "invalid"
	FindingSecret    FindingKind = "secret"
	FindingDuplicate FindingKind = "duplicate"
	FindingPrivate   FindingKind = "private"
)

// Finding is one problem in one tape file.
type Finding struct {
	Tape   string      `json:"tape"`
	Kind   FindingKind `json:"kind"`
	Detail string      `json:"detail"`
}

// LintReport is the result of checking a tape directory.
type LintReport struct {
	Dir      string    `json:"dir"`
	Tapes    int       `json:"tapes"`
	Findings []Finding `json:"findings"`
}

// OK reports whether the directory had no findings.
func (r LintReport) OK() bool { return len(r.Findings) == 0 }

// Text renders the report for a terminal, one finding per line.
func (r LintReport) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "tape lint: dir=%s tapes=%d findings=%d\n", r.Dir, r.Tapes, len(r.Findings))
	for _, f := range r.Findings {
		fmt.Fprintf(&b, "  %-9s %s: %s\n", f.Kind, f.Tape, f.Detail)
	}
	return b.String()
}

// Linter checks tape files without starting a proxy: each must decode, hold
// no secret or text a redaction rule matches, and be the only tape for its
// request and sequence number.
type Linter struct {
	matcher  Matcher
	scrubber Scrubber
}

// NewLinter builds a linter that matches requests and finds secrets the same
// way the proxy does.
func NewLinter(m Matcher, s Scrubber) Linter {
	return Linter{matcher: m, scrubber: s}
}

// Lint checks every file and returns the findings sorted by tape name. Two
// tapes are duplicates when the proxy would read them as the same recording:
// the same scope, the same request after matching, and the same sequence.
func (l Linter) Lint(files []TapeFile) []Finding {
	sorted := append([]TapeFile(nil), files...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Name < sorted[j].Name })
	var out []Finding
	first := map[string]string{}
	for _, f := range sorted {
		t, err := Decode(f.Name, f.Data)
		if err != nil {
			detail := strings.TrimPrefix(err.Error(), ErrInvalidTape.Error()+" "+f.Name+": ")
			out = append(out, Finding{Tape: f.Name, Kind: FindingInvalid, Detail: detail})
			continue
		}
		t.Request.Scope = ScopeOf(f.Name)
		for _, where := range l.scrubber.Leaks(t) {
			out = append(out, Finding{Tape: f.Name, Kind: FindingSecret, Detail: "secret in " + where})
		}
		for _, rule := range l.scrubber.PrivateLeaks(t) {
			out = append(out, Finding{Tape: f.Name, Kind: FindingPrivate, Detail: "request body matches redact rule " + rule})
		}
		key := fmt.Sprintf("%s\x00%d", l.matcher.Canonical(t.Request), t.Sequence)
		if prev, ok := first[key]; ok {
			detail := fmt.Sprintf("same request and sequence %d as %s", t.Sequence, prev)
			out = append(out, Finding{Tape: f.Name, Kind: FindingDuplicate, Detail: detail})
			continue
		}
		first[key] = f.Name
	}
	return out
}
