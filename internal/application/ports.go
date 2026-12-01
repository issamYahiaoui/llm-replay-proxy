// Package application holds the proxy use cases: passthrough, record and
// replay. It talks to the outside world only through the ports below.
package application

import (
	"context"
	"io"
	"net/http"
	"time"

	"github.com/issamYahiaoui/llm-replay-proxy/internal/domain"
)

// TapeStore persists tapes.
type TapeStore interface {
	List(ctx context.Context) ([]domain.Tape, error)
	Save(ctx context.Context, t domain.Tape) error
	Location() string
}

// UpstreamResponse is a response whose body is still being received.
type UpstreamResponse struct {
	Status  int
	Headers http.Header
	Body    io.ReadCloser
}

// Upstream sends a request to the real provider.
type Upstream interface {
	Send(ctx context.Context, r domain.Request) (*UpstreamResponse, error)
}

// ResponseSink receives the response for the client. Write sends bytes to
// the client immediately, so chunk boundaries are kept.
type ResponseSink interface {
	Start(status int, headers http.Header)
	Write(p []byte) error
}

// Clock reads monotonic time.
type Clock interface {
	Now() time.Time
}

// Sleeper waits, returning early with an error if ctx is cancelled.
type Sleeper interface {
	Sleep(ctx context.Context, d time.Duration) error
}

// SystemClock is the real clock. time.Now carries a monotonic reading.
type SystemClock struct{}

// Now returns the current time.
func (SystemClock) Now() time.Time { return time.Now() }

// SystemSleeper sleeps on a timer.
type SystemSleeper struct{}

// Sleep waits for d or until ctx is done.
func (SystemSleeper) Sleep(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
