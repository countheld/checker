package chain

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// dropped is the status that stands for a connection that broke before any answer came.
const dropped = 0

// server answers with one status after another, and remembers when it was asked and what was sent.
type server struct {
	statuses []int
	retry    string
	start    time.Time
	at       []time.Duration
	bodies   []string
}

func (s *server) RoundTrip(r *http.Request) (*http.Response, error) {
	body, _ := io.ReadAll(r.Body)
	status := s.statuses[min(len(s.at), len(s.statuses)-1)]
	s.at = append(s.at, time.Since(s.start))
	s.bodies = append(s.bodies, string(body))
	if status == dropped {
		return nil, errors.New("connection reset")
	}
	resp := &http.Response{StatusCode: status, Header: http.Header{}, Body: http.NoBody}
	if s.retry != "" {
		resp.Header.Set("Retry-After", s.retry)
	}
	return resp, nil
}

func ask(ctx context.Context, p *polite) (int, error) {
	r, _ := http.NewRequestWithContext(ctx, "POST", "http://x", strings.NewReader("question"))
	resp, err := p.RoundTrip(r)
	if err != nil {
		return 0, err
	}
	return resp.StatusCode, nil
}

func TestPolite(t *testing.T) {
	const busy = http.StatusTooManyRequests
	for name, tt := range map[string]struct {
		server server
		status int
		at     []time.Duration
	}{
		"answered at once":         {server{statuses: []int{200}}, 200, []time.Duration{0}},
		"busy twice":               {server{statuses: []int{busy, busy, 200}}, 200, []time.Duration{0, 2 * time.Second, 6 * time.Second}},
		"down for a moment":        {server{statuses: []int{502, 503, 504, 200}}, 200, []time.Duration{0, 2 * time.Second, 6 * time.Second, 14 * time.Second}},
		"the connection drops":     {server{statuses: []int{dropped, 200}}, 200, []time.Duration{0, 2 * time.Second}},
		"the server says how long": {server{statuses: []int{busy, 200}, retry: "7"}, 200, []time.Duration{0, 7 * time.Second}},
		"far too long":             {server{statuses: []int{busy, 200}, retry: "9999"}, 200, []time.Duration{0, longestWait}},
		"another error":            {server{statuses: []int{500}}, 500, []time.Duration{0}},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s := tt.server
				s.start = time.Now()
				status, err := ask(t.Context(), &polite{next: &s, wait: 2 * time.Second})
				if err != nil || status != tt.status || len(s.at) != len(tt.at) {
					t.Fatalf("got %d, %v, asked at %v", status, err, s.at)
				}
				for i := range tt.at {
					if s.at[i] != tt.at[i] || s.bodies[i] != "question" {
						t.Errorf("request %d: sent %q at %v, want it at %v", i+1, s.bodies[i], s.at[i], tt.at[i])
					}
				}
			})
		})
	}
}

func TestPoliteGivesUp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := server{statuses: []int{http.StatusTooManyRequests}}
		status, err := ask(t.Context(), &polite{next: &s, wait: time.Second})
		if err != nil || status != http.StatusTooManyRequests || len(s.at) != maxRetries+1 {
			t.Fatalf("got %d, %v after %d requests", status, err, len(s.at))
		}
	})
}

func TestPoliteGivesUpOnAConnectionThatKeepsDropping(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := server{statuses: []int{dropped}}
		if _, err := ask(t.Context(), &polite{next: &s, wait: time.Second}); err == nil || len(s.at) != maxRetries+1 {
			t.Fatalf("got %v after %d requests", err, len(s.at))
		}
	})
}

func TestPoliteSpacesRequestsOut(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := server{statuses: []int{200}, start: time.Now()}
		p := &polite{next: &s, gap: time.Second}
		for range 3 {
			if _, err := ask(t.Context(), p); err != nil {
				t.Fatal(err)
			}
		}
		if s.at[1] != time.Second || s.at[2] != 2*time.Second {
			t.Fatalf("asked at %v", s.at)
		}
	})
}

func TestPoliteStopsWhenCancelled(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		s := server{statuses: []int{http.StatusTooManyRequests}, start: time.Now()}
		if _, err := ask(ctx, &polite{next: &s, wait: time.Hour}); err == nil || len(s.at) != 1 {
			t.Fatalf("got %v after %d requests", err, len(s.at))
		}
	})
}
