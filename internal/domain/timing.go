package domain

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Timing decides how long replay waits before sending a recorded delay's
// worth of data. It is a strategy: instant, original or scaled.
type Timing interface {
	Wait(recorded time.Duration) time.Duration
	String() string
}

type instantTiming struct{}

func (instantTiming) Wait(time.Duration) time.Duration { return 0 }
func (instantTiming) String() string                   { return "instant" }

type scaledTiming struct{ factor float64 }

func (s scaledTiming) Wait(d time.Duration) time.Duration {
	return time.Duration(float64(d) * s.factor)
}

func (s scaledTiming) String() string {
	if s.factor == 1 {
		return "original"
	}
	return "scaled:" + strconv.FormatFloat(s.factor, 'f', -1, 64)
}

// Instant replays with no delays.
func Instant() Timing { return instantTiming{} }

// Original replays with the recorded delays.
func Original() Timing { return scaledTiming{factor: 1} }

// Scaled replays with recorded delays multiplied by factor.
func Scaled(factor float64) Timing { return scaledTiming{factor: factor} }

// ParseTiming reads "instant", "original" or "scaled:<factor>".
func ParseTiming(s string) (Timing, error) {
	s = strings.TrimSpace(strings.ToLower(s))
	switch {
	case s == "" || s == "instant":
		return Instant(), nil
	case s == "original":
		return Original(), nil
	case strings.HasPrefix(s, "scaled:"):
		f, err := strconv.ParseFloat(strings.TrimPrefix(s, "scaled:"), 64)
		if err != nil || f < 0 {
			return nil, fmt.Errorf("timing %q: factor must be a non-negative number", s)
		}
		return Scaled(f), nil
	default:
		return nil, fmt.Errorf("timing %q: want instant, original or scaled:<factor>", s)
	}
}
