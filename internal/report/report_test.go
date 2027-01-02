package report

import (
	"bytes"
	"encoding/json"
	"math/big"
	"strings"
	"testing"
	"time"
)

var usdc = Token{Contract: "C", Symbol: "USDC", Decimals: 7}

func amount(units int64) Amount { return usdc.Of(big.NewInt(units)) }

func TestAmounts(t *testing.T) {
	for _, tt := range []struct {
		units, exact, short string
		decimals            int
	}{
		{"0", "0", "0.00", 7},
		{"1", "0.0000001", "0.00", 7},
		{"12345000000", "1234.5", "1,234.50", 7},
		{"9999999999", "999.9999999", "999.99", 7}, // never rounded up
		{"372000000000000", "37200000", "37,200,000.00", 7},
		{"100000000000000000000000001", "100000000.000000000000000001", "100,000,000.00", 18},
		{"-12345000000", "-1234.5", "-1,234.50", 7},
		{"-1230000000", "-123", "-123.00", 7},
		{"1500", "1500", "1,500.00", 0},
		{"15", "1.5", "1.50", 1},
	} {
		units, _ := new(big.Int).SetString(tt.units, 10)
		a := Amount{Units: units, Decimals: tt.decimals}
		if a.String() != tt.exact || a.Short() != tt.short {
			t.Errorf("%s with %d decimals: got %q and %q, want %q and %q", tt.units, tt.decimals, a, a.Short(), tt.exact, tt.short)
		}
	}
}

func TestNotShown(t *testing.T) {
	for name, tt := range map[string]struct{ claimed, contract, wallets, others, borrowed, want int64 }{
		"some is not shown":               {100, 20, 30, 10, 0, 40},
		"all is shown":                    {100, 100, 0, 0, 0, 0},
		"wallets hold more than claimed":  {100, 20, 500, 0, 0, 0},
		"nothing is shown":                {100, 0, 0, 0, 0, 100},
		"borrowed money is not counted":   {100, 20, 30, 10, 25, 65},
		"borrowed and moved to the vault": {100, 100, 0, 0, 30, 30},
		"never more than the claim":       {100, 20, 30, 0, 900, 100},
	} {
		r := Report{Asset: usdc, Claimed: amount(tt.claimed), InContract: amount(tt.contract), InWallets: amount(tt.wallets),
			Borrowed: amount(tt.borrowed),
			Places:   []Place{{Amount: amount(tt.others)}, {Amount: amount(0)}}}
		r.Finish()
		if r.NotShown.Units.Cmp(big.NewInt(tt.want)) != 0 {
			t.Errorf("%s: got %s, want %d", name, r.NotShown.Units, tt.want)
		}
		if r.Claimed.Units.Int64() != tt.claimed {
			t.Errorf("%s: the claim was changed to %s", name, r.Claimed.Units)
		}
	}
}

func example() Report {
	r := Report{
		ID: "a", Name: "Vault A", Manager: "M", Ledger: 5, Time: time.Date(2026, 12, 26, 9, 30, 0, 0, time.UTC),
		Asset: usdc, Claimed: amount(1000_0000000), InContract: amount(100_0000000), InWallets: amount(0),
		Borrowed: amount(0), Wallets: []string{"G"}, Places: []Place{}, AlsoSeen: []Holding{}, AlsoOwed: []Holding{},
	}
	r.Finish()
	return r
}

func TestText(t *testing.T) {
	text := func(r Report) string {
		var out bytes.Buffer
		if err := r.Write(&out); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	plain := text(example())
	for _, want := range []string{"Vault A, by M", "USDC, a token with its own code at C", "1,000.00 USDC", "In other contracts", "Not shown", "900.00", "26 Dec 2026 09:30 UTC"} {
		if !strings.Contains(plain, want) {
			t.Errorf("%q is not in:\n%s", want, plain)
		}
	}
	if strings.Contains(plain, "at most") || strings.Contains(plain, "Loans") {
		t.Errorf("says things about tokens or loans that are not there:\n%s", plain)
	}
	r := example()
	r.AlsoSeen = []Holding{{Token: Token{Symbol: "ABC", Decimals: 7}, Wallet: "G", Amount: amount(5_0000000)}}
	r.Loans = &Loans{Owing: 2, Owed: amount(70000000), PastEnd: 1, PastEndOwed: amount(30000000), Repaid: amount(0)}
	full := text(r)
	for _, want := range []string{"at most", "5.00 ABC, no price", "2 pools still owed 7.00", "1 pools, 3.00", "repaid so far"} {
		if !strings.Contains(full, want) {
			t.Errorf("%q is not in:\n%s", want, full)
		}
	}
}

func TestTextSaysWhichWayTheUnpricedTokensCount(t *testing.T) {
	loan := []Holding{{Token: Token{Symbol: "XYZ"}, Wallet: "G", Amount: amount(2_0000000)}}
	seen := []Holding{{Token: Token{Symbol: "ABC"}, Wallet: "G", Amount: amount(5_0000000)}}
	for want, r := range map[string]func(*Report){
		"at least, before the loans below":        func(r *Report) { r.AlsoOwed = loan },
		"before the other tokens and loans below": func(r *Report) { r.AlsoOwed, r.AlsoSeen = loan, seen },
		"40.00 by linked wallets, taken off":      func(r *Report) { r.Borrowed = amount(40_0000000) },
	} {
		report := example()
		r(&report)
		var out bytes.Buffer
		if err := report.Write(&out); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), want) {
			t.Errorf("%q is not in:\n%s", want, out.String())
		}
	}
}

func TestTextSaysWhatTheOperatorCanSet(t *testing.T) {
	day := time.Date(2026, 12, 28, 16, 33, 0, 0, time.UTC)
	for want, h := range map[string]ByHand{
		"last set         28 Dec 2026, up 2.00":   {LastSet: &Setting{At: day, Change: amount(2_0000000)}},
		"last set         28 Dec 2026, down 2.00": {LastSet: &Setting{At: day, Change: amount(-2_0000000)}},
		"28 Dec 2026, to the same number":         {LastSet: &Setting{At: day, Change: amount(0)}},
		"not set since    28 Dec 2026":            {NotSetSince: &day},
		"not known: the contract runs code":       {},
	} {
		r := example()
		h.Amount = amount(300_0000000)
		r.ByHand = &h
		var out bytes.Buffer
		if err := r.Write(&out); err != nil {
			t.Fatal(err)
		}
		for _, line := range []string{"Operator can set               300.00", want} {
			if !strings.Contains(out.String(), line) {
				t.Errorf("%q is not in:\n%s", line, out.String())
			}
		}
	}
}

type fullDisk struct{ room int }

func (d *fullDisk) Write(p []byte) (int, error) {
	if d.room--; d.room < 0 {
		return 0, bytes.ErrTooLarge
	}
	return len(p), nil
}

func TestTextReportsAFailedWrite(t *testing.T) {
	for room := range 6 {
		if err := example().Write(&fullDisk{room: room}); err == nil {
			t.Errorf("no error after %d lines", room)
		}
	}
}

func TestJSONKeepsEveryDigit(t *testing.T) {
	r := example()
	r.Claimed.Units, _ = new(big.Int).SetString("123456789012345678901", 10)
	out, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"claimed":"12345678901234.5678901"`, `"also_seen":[]`, `"places":[]`, `"in_others":"0"`, `"borrowed":"0"`, `"also_owed":[]`, `"not_shown":"900"`} {
		if !strings.Contains(string(out), want) {
			t.Errorf("%s is not in %s", want, out)
		}
	}
	if strings.Contains(string(out), "loans") {
		t.Errorf("a vault that does not lend has loans: %s", out)
	}
	if strings.Contains(string(out), "by_hand") {
		t.Errorf("a vault where nobody sets an amount has one: %s", out)
	}
}

func TestWhichTokenItIs(t *testing.T) {
	for want, token := range map[string]Token{
		"XLM, Stellar's own coin":              {Symbol: "XLM", StellarAsset: "native"},
		"USDC, issued by GISSUER":              {Symbol: "USDC", StellarAsset: "USDC:GISSUER"},
		"USDC, a token with its own code at C": {Symbol: "USDC", Contract: "C"},
	} {
		if got := token.Is(); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}

func TestTheTextSaysWhenTheCodeChanged(t *testing.T) {
	token := Token{Symbol: "USDC", Decimals: 2}
	zero := token.Of(new(big.Int))
	r := Report{Name: "A", Manager: "M", Asset: token, Claimed: zero, InContract: zero, InWallets: zero, InOthers: zero, Borrowed: zero, NotShown: zero}
	for _, changed := range []bool{false, true} {
		r.CodeChanged = changed
		var out strings.Builder
		if err := r.Write(&out); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(out.String(), "code has changed") != changed {
			t.Errorf("changed %v, printed:\n%s", changed, out.String())
		}
	}
}

func TestTheTextSaysWhenTheContractIsArchived(t *testing.T) {
	token := Token{Symbol: "USDC", Decimals: 2}
	zero := token.Of(new(big.Int))
	r := Report{Name: "A", Manager: "M", Asset: token, Claimed: zero, InContract: zero, InWallets: zero, InOthers: zero, Borrowed: zero, NotShown: zero}
	for _, archived := range []bool{false, true} {
		r.Archived = archived
		var out strings.Builder
		if err := r.Write(&out); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(out.String(), "has archived") != archived {
			t.Errorf("archived %v, printed:\n%s", archived, out.String())
		}
	}
}

// "Nobody" from a maker's own statement is weaker than "nobody" read from the contract, and has to read that way.
func TestNobodyThatIsOnlyPublishedSaysSo(t *testing.T) {
	usdc := Token{Symbol: "USDC", Decimals: 7}
	zero := usdc.Of(new(big.Int))
	r := Report{Asset: usdc, Claimed: zero, InContract: zero, InWallets: zero, InOthers: zero, Borrowed: zero, NotShown: zero,
		Powers: []Power{{Can: SendOut, Source: "https://example.com/roles"}, {Can: ChangeFee}}}
	var out strings.Builder
	if err := r.Write(&out); err != nil {
		t.Fatal(err)
	}
	lines := map[string]string{}
	for line := range strings.Lines(out.String()) {
		for _, name := range []string{"Send money out", "Change the fee"} {
			if strings.Contains(line, name) {
				lines[name] = line
			}
		}
	}
	if !strings.Contains(lines["Send money out"], "going by what is published") {
		t.Errorf("a published answer reads as one from the chain: %q", lines["Send money out"])
	}
	if got := lines["Change the fee"]; !strings.Contains(got, "nobody") || strings.Contains(got, "published") {
		t.Errorf("an answer read from the contract is put in doubt: %q", got)
	}
}
