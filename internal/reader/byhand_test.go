package reader

import (
	"encoding/hex"
	"strings"
	"testing"
	"time"

	"github.com/stellar/go-stellar-sdk/xdr"

	"github.com/countheld/checker/internal/fakerpc"
)

var knownUpshift = func() (hash xdr.Hash) {
	for code := range upshiftCode {
		if strings.HasPrefix(code, "4b3d") {
			raw, err := hex.DecodeString(code)
			if err != nil {
				panic(err)
			}
			copy(hash[:], raw)
		}
	}
	return hash
}()

func setting(contract, name string, ledger uint32, before, after int64) fakerpc.Event {
	return fakerpc.Event{Contract: contract, Name: name, Ledger: ledger, Value: fakerpc.Map(
		fakerpc.Symbol("new_amount"), fakerpc.Number(after), fakerpc.Symbol("old_amount"), fakerpc.Number(before),
	)}
}

func TestTheAmountAnOperatorCanSet(t *testing.T) {
	s := upshift(t)
	s.Events = []fakerpc.Event{
		setting(vault, upshiftSetting, 30, 80000, 90000),
		setting(vault, upshiftSetting, 60, 90000, 89950), // the newest of this vault
		setting(vault, "deposit", 70, 1, 2),
		setting(other, upshiftSetting, 80, 1, 2),
		setting(vault, upshiftSetting, 101, 89950, 1), // after the moment the amounts are from
	}
	// One page of events at a time must give the same answer as all of them at once.
	s.Since = 5
	for _, window := range []uint32{0, 7} {
		s.Window = window
		r, err := check(t, s, "upshift")
		if err != nil {
			t.Fatal(err)
		}
		h := r.ByHand
		if h == nil || h.Amount.String() != "899.5" || h.NotSetSince != nil || h.LastSet == nil {
			t.Fatalf("window %d: got %+v", window, h)
		}
		if !h.LastSet.At.Equal(s.ClosedAt(60)) || h.LastSet.Change.String() != "-0.5" {
			t.Errorf("window %d: last set %v by %s", window, h.LastSet.At, h.LastSet.Change)
		}
	}
}

func TestManySettingsInOneLedger(t *testing.T) {
	s := upshift(t)
	for i := range int64(250) { // more than two pages
		s.Events = append(s.Events, setting(vault, upshiftSetting, 100, i, i+1))
	}
	s.Events = append(s.Events, setting(vault, upshiftSetting, 100, 0, 700))
	r, err := check(t, s, "upshift")
	if err != nil {
		t.Fatal(err)
	}
	if r.ByHand.LastSet == nil || r.ByHand.LastSet.Change.String() != "7" {
		t.Errorf("got %+v", r.ByHand.LastSet)
	}
}

func TestAnAmountNotSetInTheDaysKept(t *testing.T) {
	s := upshift(t)
	s.Oldest = 10
	r, err := check(t, s, "upshift")
	if err != nil {
		t.Fatal(err)
	}
	h := r.ByHand
	if h.LastSet != nil || h.NotSetSince == nil {
		t.Fatalf("got %+v", h)
	}
	// Events are looked through from a little after the oldest ledger, so the date given must not be earlier than that.
	if h.NotSetSince.Before(s.ClosedAt(30)) || h.NotSetSince.After(s.ClosedAt(10).Add(5*time.Minute)) {
		t.Errorf("not set since %v", h.NotSetSince)
	}
}

func TestNoDateForCodeWeHaveNotRead(t *testing.T) {
	s := upshift(t)
	s.Code[vault] = xdr.Hash{9}
	s.Events = []fakerpc.Event{setting(vault, upshiftSetting, 60, 1, 2)}
	r, err := check(t, s, "upshift")
	if err != nil {
		t.Fatal(err)
	}
	if h := r.ByHand; h.Amount.String() != "899.5" || h.LastSet != nil || h.NotSetSince != nil {
		t.Errorf("got %+v", h)
	}
}

func TestAnEventWeCannotReadIsAnError(t *testing.T) {
	s := upshift(t)
	s.Events = []fakerpc.Event{{Contract: vault, Name: upshiftSetting, Ledger: 60, Value: fakerpc.Number(1)}}
	if _, err := check(t, s, "upshift"); err == nil || !strings.Contains(err.Error(), "last set") {
		t.Errorf("got %v", err)
	}
}

func TestOneNumberNotWrittenSince(t *testing.T) {
	s := fakerpc.New(t)
	aToken(s, usdc, "USDC", 2)
	name := func(n string) xdr.ScVal { return fakerpc.List(fakerpc.Symbol(n)) }
	s.Contracts[vault] = fakerpc.Pairs(name("AssetAddress"), fakerpc.Address(usdc), name("Treasury"), fakerpc.Address(wallet), name("TotalAssets"), fakerpc.Number(5000))
	say(s, vault+" total_assets", fakerpc.Number(5000))
	say(s, usdc+" balance "+vault, fakerpc.Number(0))
	say(s, usdc+" balance "+wallet, fakerpc.Number(4000))
	say(s, usdc+" allowance "+wallet+" "+vault, fakerpc.Number(0))
	lendingPools(s, wallet)

	s.Oldest, s.Written[vault] = 10, 60
	r, err := check(t, s, "untangled")
	if err != nil {
		t.Fatal(err)
	}
	h := r.ByHand
	if h == nil || h.Amount.String() != "50" || h.LastSet != nil || h.NotSetSince == nil || !h.NotSetSince.Equal(s.ClosedAt(60)) {
		t.Fatalf("got %+v", h)
	}

	s.Written[vault] = 2 // before anything the server still keeps
	if r, err = check(t, s, "untangled"); err != nil {
		t.Fatal(err)
	}
	if h = r.ByHand; h.NotSetSince.Before(s.ClosedAt(10)) || h.NotSetSince.After(s.ClosedAt(10).Add(5*time.Minute)) {
		t.Errorf("not set since %v", h.NotSetSince)
	}

	s.Contracts[vault] = fakerpc.Pairs(name("AssetAddress"), fakerpc.Address(usdc), name("Treasury"), fakerpc.Address(wallet))
	if _, err := check(t, s, "untangled"); err == nil || !strings.Contains(err.Error(), "TotalAssets") {
		t.Errorf("a total kept somewhere else: got %v", err)
	}
}
