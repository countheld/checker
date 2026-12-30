package chain

import (
	"net/http"
	"strconv"
	"sync"
	"time"
)

// polite spaces requests out, and asks again when a request fails in a way that passes: the server says it was asked too
// much, it is down for a moment, or the connection drops. Free servers turn away bursts. Every request the checker
// makes only reads, so asking again does no harm.
type polite struct {
	next http.RoundTripper
	gap  time.Duration // least time between two requests
	wait time.Duration // first wait before asking again; it doubles each time

	mu   sync.Mutex
	turn time.Time // when the next request may go
}

const (
	maxRetries  = 5
	longestWait = 30 * time.Second
)

// RoundTrip sends one request, again while it fails in a way that passes.
func (p *polite) RoundTrip(r *http.Request) (*http.Response, error) {
	wait := p.wait
	for tries := 0; ; tries++ {
		if err := sleep(r, p.reserve()); err != nil {
			return nil, err
		}
		resp, err := p.next.RoundTrip(r)
		if !passing(r, resp, err) || tries == maxRetries || r.GetBody == nil {
			return resp, err
		}
		pause := wait
		if err == nil {
			if seconds, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && seconds > 0 {
				pause = min(time.Duration(seconds)*time.Second, longestWait)
			}
			resp.Body.Close()
		}
		p.holdOff(pause)
		wait *= 2

		// A request's body can be read only once, so the next try needs a new one.
		body, err := r.GetBody()
		if err != nil {
			return nil, err
		}
		r = r.Clone(r.Context())
		r.Body = body
	}
}

// passing says whether a failed request is worth sending again.
func passing(r *http.Request, resp *http.Response, err error) bool {
	if err != nil {
		return r.Context().Err() == nil // not when we ran out of time ourselves
	}
	switch resp.StatusCode {
	case http.StatusTooManyRequests, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	}
	return false
}

// reserve takes the next free turn and says how long to wait for it.
func (p *polite) reserve() time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now()
	if p.turn.Before(now) {
		p.turn = now
	}
	wait := p.turn.Sub(now)
	p.turn = p.turn.Add(p.gap)
	return wait
}

// holdOff makes every later request wait, not only the one that was refused.
func (p *polite) holdOff(pause time.Duration) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if until := time.Now().Add(pause); until.After(p.turn) {
		p.turn = until
	}
}

func sleep(r *http.Request, d time.Duration) error {
	select {
	case <-r.Context().Done():
		return r.Context().Err()
	case <-time.After(d):
		return nil
	}
}
