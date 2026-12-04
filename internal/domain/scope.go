package domain

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// ScopeHeader selects the tape scope of a request. The proxy reads it and
// removes it, so it is never forwarded, matched as a header or recorded.
const ScopeHeader = "X-Tape-Scope"

// MaxScopeLength bounds a scope name.
const MaxScopeLength = 200

// ErrInvalidScope is returned for a scope that is not a safe relative path.
var ErrInvalidScope = errors.New("invalid tape scope")

var scopeSegment = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]*$`)

// ParseScope validates a scope name. A scope is one or more segments joined
// by "/", each made of letters, digits, ".", "_" and "-", and not starting
// with a dot, so it always names a subdirectory inside the tape directory.
// Surrounding whitespace and slashes are trimmed; an empty value means no scope.
func ParseScope(s string) (string, error) {
	s = strings.Trim(strings.TrimSpace(s), "/")
	if s == "" {
		return "", nil
	}
	if len(s) > MaxScopeLength {
		return "", fmt.Errorf("%w: longer than %d characters", ErrInvalidScope, MaxScopeLength)
	}
	for _, seg := range strings.Split(s, "/") {
		if !scopeSegment.MatchString(seg) {
			return "", fmt.Errorf("%w %q: use segments of letters, digits, '.', '_' and '-' joined by '/', none starting with '.'", ErrInvalidScope, s)
		}
	}
	return s, nil
}

// ScopedName joins a scope and a tape file stem into a tape name.
func ScopedName(scope, stem string) string {
	if scope == "" {
		return stem
	}
	return scope + "/" + stem
}
