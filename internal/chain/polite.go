package chain

import (
	"net/http"
	"strconv"
	"sync"
	"time"
)

// polite spaces requests out, and waits when the server says it was asked too much. Free servers turn away bursts.
type polite struct {
	next http.RoundTripper
	gap  time.Duration // least time between two requests
	wait time.Duration // first wait after "too many requests"; it doubles each time

	mu   sync.Mutex
	turn time.Time // when the next request may go
}

const (
	maxRefusals = 5
	longestWait = 30 * time.Second
)

// RoundTrip sends one request, again if the server was too busy to answer it.
func (p *polite) RoundTrip(r *http.Request) (*http.Response, error) {
	wait := p.wait
	for refusals := 0; ; refusals++ {
		if err := sleep(r, p.reserve()); err != nil {
			return nil, err
		}
		resp, err := p.next.RoundTrip(r)
		if err != nil || resp.StatusCode != http.StatusTooManyRequests || refusals == maxRefusals || r.GetBody == nil {
			return resp, err
		}
		pause := wait
		if seconds, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && seconds > 0 {
			pause = min(time.Duration(seconds)*time.Second, longestWait)
		}
		resp.Body.Close()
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
