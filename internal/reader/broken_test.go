package reader

import (
	"context"
	"io"
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/countheld/checker/internal/chain"
	"github.com/countheld/checker/internal/fakerpc"
	"github.com/countheld/checker/internal/report"

	"github.com/countheld/registry"
)

// figures is everything in a report that says where money is or who can move it. Prices are left out: they are others'
// figures, and a report says so when it could not get them.
func figures(r report.Report) report.Report {
	r.OtherWorth, r.PriceError = nil, ""
	for i := range r.AlsoSeen {
		r.AlsoSeen[i].Price = nil
	}
	for i := range r.AlsoOwed {
		r.AlsoOwed[i].Price = nil
	}
	return r
}

// A server can refuse, fail, or answer with nothing in it. Whichever request that happens to, the report must fail or
// come out the same: an answer that never came must not be read as "there is nothing there".
func TestABrokenAnswerNeverChangesAFigure(t *testing.T) {
	// Many requests go out side by side, and closing each connection after use runs a computer out of them.
	shared := http.DefaultTransport.(*http.Transport)
	idle := shared.MaxIdleConnsPerHost
	shared.MaxIdleConnsPerHost = 16
	t.Cleanup(func() { shared.MaxIdleConnsPerHost = idle })

	answer := func(w http.ResponseWriter, body string) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, body)
	}
	spoils := map[string]func(http.ResponseWriter, string){
		"a server error":  func(w http.ResponseWriter, _ string) { w.WriteHeader(http.StatusInternalServerError) },
		"an empty result": func(w http.ResponseWriter, id string) { answer(w, `{"jsonrpc":"2.0","id":`+id+`,"result":{}}`) },
		"half an answer":  func(w http.ResponseWriter, id string) { answer(w, `{"jsonrpc":"2.0","id":`+id+`,"result":{`) },
	}
	vaults := map[string]struct {
		reader string
		server func(*testing.T) *fakerpc.Server
		tokens []string
	}{
		"upshift":              {"upshift", upshift, []string{other}},
		"upshift with prices":  {"upshift", priced, []string{other}},
		"upshift with a loan":  {"upshift", withALoan, []string{other}},
		"upshift with deposit": {"upshift", withADeposit, []string{other}},
		"defindex":             {"defindex", defindex, nil},
		"defa":                 {"defa", defa, nil},
		"untangled":            {"untangled", untangledVault, nil},
	}
	for name, v := range vaults {
		s := v.server(t)
		if _, ok := s.Contracts[vault]; !ok {
			s.Contracts[vault] = nil
		}
		read := func() (report.Report, error) {
			c := chain.New(s.URL, 0)
			defer c.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			return Read(ctx, c, registry.Vault{ID: "a", Name: "A", Manager: "M", Contract: vault, Reader: v.reader, WalletTokens: v.tokens})
		}
		whole, err := read()
		if err != nil {
			t.Fatalf("%s with nothing broken: %v", name, err)
		}
		requests := s.Requests()
		for how, spoil := range spoils {
			for at := 1; at <= requests; at++ {
				s.Break(func(w http.ResponseWriter, request int, id string) bool {
					if request != at {
						return false
					}
					spoil(w, id)
					return true
				})
				if got, err := read(); err == nil && !reflect.DeepEqual(figures(got), figures(whole)) {
					t.Errorf("%s, %s to request %d of %d: a different report and no error\n got %+v\nwant %+v", name, how, at, requests, got, whole)
				}
			}
		}
	}
}

func withALoan(t *testing.T) *fakerpc.Server {
	s := upshift(t)
	borrow(s, usdc, 5000, 1_000_000_000_000)
	return s
}

func withADeposit(t *testing.T) *fakerpc.Server {
	s := upshift(t)
	putIn(s, blendPools[0], wallet, usdc, 5000, 1_000_000_000_000)
	return s
}
