package reader

import (
	"math/big"
	"testing"
	"time"

	"github.com/countheld/checker/internal/fakerpc"
	"github.com/countheld/checker/internal/report"
)

// quoted makes the price feed say what one token is worth, in dollars with 8 decimals, and when it was published.
func quoted(s *fakerpc.Server, token string, units int64, at time.Time) {
	say(s, priceFeed+" lastprice "+token, fakerpc.Map(
		fakerpc.Symbol("price"), fakerpc.Number(units),
		fakerpc.Symbol("timestamp"), fakerpc.U64(uint64(at.Unix()))))
}

// priced is a vault whose wallet holds 500 of another token with 7 decimals. The vault's own token is worth 1 dollar.
func priced(t *testing.T) *fakerpc.Server {
	s := upshift(t)
	say(s, priceFeed+" decimals", fakerpc.U32(8))
	quoted(s, usdc, 1_0000_0000, s.ClosedAt(100))
	quoted(s, other, 2_0000_0000, s.ClosedAt(100))
	return s
}

// Another token is valued in the vault's own asset, and no amount that was seen changes.
func TestAnotherTokenIsValuedWhereAPriceIsPublished(t *testing.T) {
	r, err := check(t, priced(t), "upshift", other)
	if err != nil {
		t.Fatal(err)
	}
	amounts(t, r, "1000", "100.5", "200", "699.5")
	// 1.5 of a token with 3 decimals, at 2 dollars, in a token with 2 decimals.
	h := r.AlsoSeen[0]
	if h.Amount.String() != "1.5" || h.Price == nil || h.Price.USD.String() != "2" || h.Price.Worth.String() != "3" {
		t.Fatalf("holding: %s %+v", h.Amount, h.Price)
	}
	if r.OtherWorth == nil || r.OtherWorth.String() != "3" || r.PriceError != "" {
		t.Errorf("together: %v %q", r.OtherWorth, r.PriceError)
	}
}

// A price that was never published, or is more than a day old, is no price. Nothing is put in its place.
func TestATokenWithoutAFreshPriceHasNoValue(t *testing.T) {
	for name, change := range map[string]func(*fakerpc.Server){
		"not listed":           func(s *fakerpc.Server) { say(s, priceFeed+" lastprice "+other, fakerpc.Void()) },
		"old":                  func(s *fakerpc.Server) { quoted(s, other, 2_0000_0000, s.ClosedAt(100).Add(-25*time.Hour)) },
		"the asset has no one": func(s *fakerpc.Server) { say(s, priceFeed+" lastprice "+usdc, fakerpc.Void()) },
	} {
		s := priced(t)
		change(s)
		r, err := check(t, s, "upshift", other)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if r.AlsoSeen[0].Price != nil || r.OtherWorth != nil || r.PriceError != "" {
			t.Errorf("%s: %+v %v %q", name, r.AlsoSeen[0].Price, r.OtherWorth, r.PriceError)
		}
	}
}

// The prices are somebody else's figures. Not getting them is said, and the amounts that were seen still stand.
func TestAPriceFeedThatCannotBeReadIsSaid(t *testing.T) {
	s := upshift(t)
	r, err := check(t, s, "upshift", other)
	if err != nil {
		t.Fatal(err)
	}
	amounts(t, r, "1000", "100.5", "200", "699.5")
	if r.PriceError == "" || r.OtherWorth != nil {
		t.Errorf("got %q %v", r.PriceError, r.OtherWorth)
	}
}

// What a wallet borrowed is not its own. It comes off the value, and if it cannot be priced there is no total.
func TestBorrowedTokensComeOffTheValue(t *testing.T) {
	asset := report.Token{Contract: usdc, Decimals: 6}
	token := report.Token{Contract: other, Decimals: 6}
	debt := report.Token{Contract: pool1, Decimals: 6}
	held := func() report.Report {
		return report.Report{Contract: vault, Asset: asset,
			AlsoSeen: []report.Holding{{Token: token, Wallet: wallet, Amount: token.Of(big.NewInt(100))}},
			AlsoOwed: []report.Holding{{Token: debt, Wallet: wallet, Amount: debt.Of(big.NewInt(30))}}}
	}
	one := &quote{price: big.NewInt(1), at: time.Now()}
	r := held()
	setWorth(&r, map[string]*quote{usdc: one, other: one, pool1: one}, 8)
	if r.OtherWorth == nil || r.OtherWorth.Units.Int64() != 70 {
		t.Errorf("with the debt priced: %v", r.OtherWorth)
	}
	r = held()
	setWorth(&r, map[string]*quote{usdc: one, other: one}, 8)
	if r.OtherWorth != nil || r.AlsoSeen[0].Price == nil {
		t.Errorf("with the debt not priced: %v %+v", r.OtherWorth, r.AlsoSeen[0].Price)
	}
}
