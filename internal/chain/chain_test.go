package chain

import (
	"context"
	"errors"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/stellar/go-stellar-sdk/xdr"

	"github.com/countheld/checker/internal/fakerpc"
)

var (
	vault   = fakerpc.Contract(1)
	token   = fakerpc.Contract(2)
	account = fakerpc.Account(3)
)

func start(t *testing.T) (*fakerpc.Server, *Client) {
	s := fakerpc.New(t)
	c := New(s.URL, 0)
	c.pause = time.Millisecond
	t.Cleanup(func() { c.Close() })
	return s, c
}

func TestBalance(t *testing.T) {
	ask := token + " balance " + account
	for name, tt := range map[string]struct {
		answer  fakerpc.Answer
		classic bool
		want    int64
		fail    string
	}{
		"holds some":                           {answer: fakerpc.Answer{Value: fakerpc.Number(42)}, want: 42},
		"never agreed to hold it":              {answer: fakerpc.Answer{Fail: fakerpc.NoTrustline}, classic: true, want: 0},
		"another token's own error 13":         {answer: fakerpc.Answer{Fail: fakerpc.NoTrustline}, fail: "refused"},
		"an account that does not exist":       {answer: fakerpc.Answer{Fail: fakerpc.NoAccount}, classic: true, want: 0},
		"another token's own error 6":          {answer: fakerpc.Answer{Fail: fakerpc.NoAccount}, fail: "refused"},
		"a classic asset with another error":   {answer: fakerpc.Answer{Fail: "HostError: Error(Contract, #10)"}, classic: true, fail: "refused"},
		"not a number":                         {answer: fakerpc.Answer{Value: fakerpc.Text("42")}, fail: "want a number"},
		"error 13 from somewhere further down": {answer: fakerpc.Answer{Fail: "HostError: Error(Value, InvalidInput)\nError(Contract, #13)"}, classic: true, fail: "refused"},
	} {
		t.Run(name, func(t *testing.T) {
			s, c := start(t)
			s.Calls[ask] = tt.answer
			s.Contracts[token] = nil
			s.Classic[token] = tt.classic
			var got *big.Int
			err := c.All(t.Context(), c.Balance(&got, token, account))
			if tt.fail != "" {
				if err == nil || !strings.Contains(err.Error(), tt.fail) || got != nil {
					t.Fatalf("got %v and error %v, want only an error with %q", got, err, tt.fail)
				}
				return
			}
			if err != nil || got.Int64() != tt.want {
				t.Fatalf("got %v, %v, want %d", got, err, tt.want)
			}
		})
	}
}

func TestRefusalKeepsOnlyTheFirstLine(t *testing.T) {
	s, c := start(t)
	s.Calls[vault+" total"] = fakerpc.Answer{Fail: "HostError: Error(Contract, #7)\nlong log"}
	var n *big.Int
	err := c.All(t.Context(), c.Number(&n, vault, "total"))
	var refused *RefusedError
	if !errors.As(err, &refused) || refused.Code != "7" || strings.Contains(err.Error(), "long log") {
		t.Fatalf("got %v", err)
	}
}

func TestServerErrorIsNotZero(t *testing.T) {
	_, c := start(t)
	var n *big.Int
	if err := c.All(t.Context(), c.Number(&n, vault, "total")); err == nil || n != nil {
		t.Fatalf("got %v, %v", n, err)
	}
}

// changing answers reads from a list of rounds, two reads a round.
func changing(rounds [][2]Seen) (reads []Read, asked *int) {
	asked = new(int)
	calls := [2]int{}
	for i := range 2 {
		reads = append(reads, func(context.Context) (Seen, error) {
			round := calls[i]
			calls[i]++
			if i == 0 {
				*asked++
			}
			return rounds[min(round, len(rounds)-1)][i], nil
		})
	}
	return reads, asked
}

func TestOneMoment(t *testing.T) {
	at := func(ledger uint32, raw string) Seen { return Seen{Ledger: ledger, Raw: raw} }
	for name, tt := range map[string]struct {
		rounds [][2]Seen
		ledger uint32
		asked  int
		fail   bool
	}{
		"same ledger at once":       {rounds: [][2]Seen{{at(5, "a"), at(5, "b")}}, ledger: 5, asked: 1},
		"same ledger later":         {rounds: [][2]Seen{{at(5, "a"), at(6, "b")}, {at(7, "c"), at(7, "d")}}, ledger: 7, asked: 2},
		"nothing changed":           {rounds: [][2]Seen{{at(5, "a"), at(6, "b")}, {at(7, "a"), at(8, "b")}}, ledger: 6, asked: 2},
		"changed, then stood still": {rounds: [][2]Seen{{at(5, "a"), at(6, "b")}, {at(7, "a"), at(8, "x")}, {at(9, "a"), at(10, "x")}}, ledger: 8, asked: 3},
	} {
		t.Run(name, func(t *testing.T) {
			reads, asked := changing(tt.rounds)
			ledger, err := (&Client{}).OneMoment(t.Context(), reads, nil)
			if err != nil || ledger != tt.ledger || *asked != tt.asked {
				t.Fatalf("got ledger %d after %d rounds, %v; want %d after %d", ledger, *asked, err, tt.ledger, tt.asked)
			}
		})
	}
}

func TestOneMomentGivesUp(t *testing.T) {
	n := uint32(0)
	read := func(context.Context) (Seen, error) { n++; return Seen{Ledger: n, Raw: string(rune('a' + n))}, nil }
	second := func(context.Context) (Seen, error) { return Seen{Ledger: 1000}, nil }
	if _, err := (&Client{}).OneMoment(t.Context(), []Read{read, second}, nil); err == nil || n != maxTries {
		t.Fatalf("got %v after %d tries", err, n)
	}
}

func TestOneMomentStopsWhenCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	n := uint32(0)
	first := func(context.Context) (Seen, error) { cancel(); n++; return Seen{Ledger: 1}, nil }
	second := func(context.Context) (Seen, error) { return Seen{Ledger: 2}, nil }
	if _, err := (&Client{pause: time.Hour}).OneMoment(ctx, []Read{first, second}, nil); !errors.Is(err, context.Canceled) || n != 1 {
		t.Fatalf("got %v after %d tries", err, n)
	}
}

// still answers as its list says, one entry each time it is asked.
func still(answers ...Seen) (Read, *int) {
	asked := new(int)
	return func(context.Context) (Seen, error) {
		s := answers[min(*asked, len(answers)-1)]
		*asked++
		return s, nil
	}, asked
}

// A number that grows with every ledger never stands still, so the reads that have it must all land in one ledger. What
// seldom changes is asked around them, and does not add to what has to fit.
func TestOneMomentAsksWhatSeldomChangesBeforeAndAfter(t *testing.T) {
	at := func(ledger uint32, raw string) Seen { return Seen{Ledger: ledger, Raw: raw} }
	for name, tt := range map[string]struct {
		rounds [][2]Seen
		steady []Seen
		ledger uint32
		asked  int // how often the steady read was asked
		fail   bool
	}{
		"same before and after": {rounds: [][2]Seen{{at(5, "a"), at(5, "b")}}, steady: []Seen{at(4, "s"), at(6, "s")}, ledger: 5, asked: 2},
		"it moved, so read again": {
			rounds: [][2]Seen{{at(5, "a"), at(5, "b")}, {at(8, "c"), at(8, "d")}},
			steady: []Seen{at(4, "s"), at(6, "t"), at(9, "t")}, ledger: 8, asked: 3},
		// Rounds from before the change must not be matched with what was read after it.
		"a round from before it moved is forgotten": {
			rounds: [][2]Seen{{at(5, "a"), at(5, "b")}, {at(7, "a"), at(8, "b")}, {at(9, "a"), at(10, "b")}},
			steady: []Seen{at(4, "s"), at(6, "t"), at(11, "t")}, ledger: 8, asked: 3},
		"a server that is behind does not count as after": {
			rounds: [][2]Seen{{at(5, "a"), at(5, "b")}, {at(8, "c"), at(8, "d")}},
			steady: []Seen{at(4, "s"), at(3, "s"), at(9, "s")}, ledger: 8, asked: 3},
	} {
		t.Run(name, func(t *testing.T) {
			reads, _ := changing(tt.rounds)
			steady, asked := still(tt.steady...)
			ledger, err := (&Client{}).OneMoment(t.Context(), reads, []Read{steady})
			if err != nil || ledger != tt.ledger || *asked != tt.asked {
				t.Fatalf("got ledger %d, steady asked %d times, %v; want %d and %d", ledger, *asked, err, tt.ledger, tt.asked)
			}
		})
	}
}

func TestOneMomentGivesUpWhenWhatSeldomChangesKeepsChanging(t *testing.T) {
	read := func(context.Context) (Seen, error) { return Seen{Ledger: 5}, nil }
	n := 0
	steady := func(context.Context) (Seen, error) { n++; return Seen{Ledger: 5, Raw: string(rune('a' + n))}, nil }
	if _, err := (&Client{}).OneMoment(t.Context(), []Read{read}, []Read{steady}); err == nil || n != maxTries+1 {
		t.Fatalf("got %v after %d reads", err, n)
	}
}

func TestStorage(t *testing.T) {
	s, c := start(t)
	s.Contracts[vault] = fakerpc.Pairs(
		fakerpc.List(fakerpc.Symbol("Treasury")), fakerpc.Address(account),
		fakerpc.Symbol("Plain"), fakerpc.U32(7),
		fakerpc.List(fakerpc.Symbol("Balance"), fakerpc.Address(account)), fakerpc.Number(1), // not a plain name
		fakerpc.List(fakerpc.Symbol("Ends")), fakerpc.U64(1_700_000_000),
		fakerpc.List(fakerpc.Symbol("Huge")), fakerpc.U64(1<<63),
		fakerpc.List(fakerpc.Symbol("Pools")), fakerpc.Map(fakerpc.Address(token), fakerpc.U32(1)),
		fakerpc.List(fakerpc.Symbol("State")), fakerpc.Map(fakerpc.Symbol("repaid"), fakerpc.Number(9)),
	)
	var kept map[string]Storage
	if err := c.All(t.Context(), c.Storage(&kept, vault)); err != nil {
		t.Fatal(err)
	}
	k := kept[vault]
	if got, err := k.Address("Treasury"); err != nil || got != account {
		t.Errorf("Treasury: %s, %v", got, err)
	}
	if got, err := k.Number("Plain"); err != nil || got.Int64() != 7 {
		t.Errorf("Plain: %v, %v", got, err)
	}
	if got, err := k.Time("Ends"); err != nil || got.Unix() != 1_700_000_000 {
		t.Errorf("Ends: %v, %v", got, err)
	}
	if got, err := k.Keys("Pools"); err != nil || len(got) != 1 || got[0] != token {
		t.Errorf("Pools: %v, %v", got, err)
	}
	state, err := k.Fields("State")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := state.Number("repaid"); err != nil || got.Int64() != 9 {
		t.Errorf("repaid: %v, %v", got, err)
	}
	if k.Has("Balance") {
		t.Error("a key with an address in it was taken for a plain name")
	}
	for name, err := range map[string]error{
		"nothing there": second(k.Number("Nope")), "not a number": second(k.Number("Treasury")),
		"not an address": second(k.Address("Plain")), "not a moment": second(k.Time("Huge")),
		"not a map": second(k.Fields("Plain")), "keys are not addresses": second(k.Keys("State")),
	} {
		if err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func second[T any](_ T, err error) error { return err }

func TestAMissingContractIsAnError(t *testing.T) {
	s, c := start(t)
	s.Contracts[vault] = nil
	var kept map[string]Storage
	if err := c.All(t.Context(), c.Storage(&kept, vault, token)); err == nil || !strings.Contains(err.Error(), token) {
		t.Fatalf("got %v", err)
	}
}

func TestNumbers(t *testing.T) {
	for want, v := range map[string]xdr.ScVal{
		"7":                    fakerpc.U32(7),
		"18446744073709551615": fakerpc.U64(1<<64 - 1),
		"-5":                   fakerpc.Number(-5),
		"18446744073709551617": {Type: xdr.ScValTypeScvI128, I128: &xdr.Int128Parts{Hi: 1, Lo: 1}},
		"340282366920938463463374607431768211455": {Type: xdr.ScValTypeScvU128, U128: &xdr.UInt128Parts{Hi: 1<<64 - 1, Lo: 1<<64 - 1}},
	} {
		if got, err := Number(v); err != nil || got.String() != want {
			t.Errorf("got %v, %v, want %s", got, err, want)
		}
	}
}

func TestAddresses(t *testing.T) {
	got, err := Addresses(fakerpc.List(fakerpc.Address(account), fakerpc.Address(vault)))
	if err != nil || len(got) != 2 || got[0] != account || got[1] != vault {
		t.Errorf("got %v, %v", got, err)
	}
	if _, err := Addresses(fakerpc.List(fakerpc.U32(1))); err == nil {
		t.Error("a number was taken for an address")
	}
	if _, err := Addresses(fakerpc.U32(1)); err == nil {
		t.Error("a number was taken for a list")
	}
	for _, bad := range []string{"", "GABC", account[:55] + "A", "SAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAACCI"} {
		if _, err := AddressValue(bad); err == nil {
			t.Errorf("%q was taken for an address", bad)
		}
	}
}

func TestClosedByWaitsForAServerThatIsBehind(t *testing.T) {
	s, c := start(t)
	c.pause = time.Millisecond
	s.Ledger = func(request int) uint32 {
		if request == 2 { // the first time the ledger itself is asked for
			return 99
		}
		return 100
	}
	if at, err := c.ClosedBy(t.Context(), 100); err != nil || !at.Equal(s.ClosedAt(100)) {
		t.Fatalf("got %v, %v", at, err)
	}
	s.Ledger = func(int) uint32 { return 99 }
	if at, err := c.ClosedBy(t.Context(), 100); err == nil {
		t.Fatalf("no error for a ledger the server never has, and got %v", at)
	}
}

// Two rounds of reading count as one moment only when every answer is the same, so a read has to say what it saw.
func TestAChangeInWhatAContractKeepsOrRunsIsNoticed(t *testing.T) {
	s, c := start(t)
	var kept map[string]Storage
	var code map[string]string
	answers := func() (storage, run string) {
		t.Helper()
		first, err := c.Storage(&kept, vault)(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		second, err := c.Code(&code, vault)(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return first.Raw, second.Raw
	}
	s.Contracts[vault] = fakerpc.Pairs(fakerpc.List(fakerpc.Symbol("Total")), fakerpc.Number(1))
	storage, run := answers()
	s.Contracts[vault] = fakerpc.Pairs(fakerpc.List(fakerpc.Symbol("Total")), fakerpc.Number(2))
	changed, same := answers()
	if storage == "" || changed == storage || same != run {
		t.Errorf("after a change in what it keeps: storage noticed %v, code unchanged %v", changed != storage, same == run)
	}
	s.Code[vault] = xdr.Hash{9}
	if _, other := answers(); run == "" || other == run {
		t.Error("a change of code was not noticed")
	}
}
