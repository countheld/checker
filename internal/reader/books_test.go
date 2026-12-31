package reader

import (
	"encoding/hex"
	"math/big"
	"strings"
	"testing"

	"github.com/countheld/checker/internal/chain"

	"github.com/stellar/go-stellar-sdk/xdr"

	"github.com/countheld/checker/internal/fakerpc"
)

// lendingPools puts the pools that wallets are asked about on the fake chain, with nothing in them or owed.
func lendingPools(s *fakerpc.Server, wallets ...string) {
	raw, err := hex.DecodeString(blendPoolCode)
	if err != nil {
		panic(err)
	}
	for _, pool := range blendPools {
		s.Contracts[pool] = nil
		s.Code[pool] = xdr.Hash(raw)
		for _, who := range wallets {
			say(s, pool+" get_positions "+who, positions(fakerpc.Map(), fakerpc.Map(), fakerpc.Map()))
		}
	}
}

// borrow makes the wallet owe units of the token, which is asset number 1 of the first pool, at the rate.
func borrow(s *fakerpc.Server, token string, units, rate int64) {
	pool := blendPools[0]
	say(s, pool+" get_positions "+wallet, positions(fakerpc.Map(), fakerpc.Map(),
		fakerpc.Map(fakerpc.U32(1), fakerpc.Number(units))))
	say(s, pool+" get_reserve_list", fakerpc.List(fakerpc.Address(fakerpc.Contract(30)), fakerpc.Address(token)))
	say(s, pool+" get_reserve "+token, fakerpc.Map(fakerpc.Symbol("data"),
		fakerpc.Map(fakerpc.Symbol("d_rate"), fakerpc.Number(rate), fakerpc.Symbol("b_rate"), fakerpc.Number(1_000_000_000_000))))
}

// putIn makes a wallet have units of the token in a pool, as asset number 1, at the rate. Half of it backs loans.
func putIn(s *fakerpc.Server, pool, who, token string, units, rate int64) {
	say(s, pool+" get_positions "+who, positions(
		fakerpc.Map(fakerpc.U32(1), fakerpc.Number(units-units/2)),
		fakerpc.Map(fakerpc.U32(1), fakerpc.Number(units/2)),
		fakerpc.Map()))
	say(s, pool+" get_reserve_list", fakerpc.List(fakerpc.Address(fakerpc.Contract(30)), fakerpc.Address(token)))
	say(s, pool+" get_reserve "+token, fakerpc.Map(fakerpc.Symbol("data"),
		fakerpc.Map(fakerpc.Symbol("b_rate"), fakerpc.Number(rate), fakerpc.Symbol("d_rate"), fakerpc.Number(rate))))
}

func TestWhatLinkedWalletsPutInPools(t *testing.T) {
	const one = 1_000_000_000_000
	s := upshift(t)
	putIn(s, blendPools[0], wallet, usdc, 1001, 2*one) // 20.02
	putIn(s, blendPools[0], second, usdc, 150, 2*one)  // 3
	putIn(s, blendPools[1], wallet, usdc, 3, one-1)    // 0.02, rounded down
	r, err := check(t, s, "upshift")
	if err != nil {
		t.Fatal(err)
	}
	// The vault claims 1000, and 699.5 of it is not shown without the deposits.
	amounts(t, r, "1000", "100.5", "200", "676.46")
	if r.InOthers.String() != "23.04" || len(r.Places) != 2 ||
		r.Places[0].Contract != blendPools[0] || r.Places[0].Amount.String() != "23.02" ||
		r.Places[1].Contract != blendPools[1] || r.Places[1].Amount.String() != "0.02" {
		t.Errorf("in other contracts %s: %+v", r.InOthers, r.Places)
	}
}

func TestAnotherTokenInAPoolIsSeenWithoutAPrice(t *testing.T) {
	s := upshift(t)
	putIn(s, blendPools[0], second, other, 500, 1_000_000_000_000) // the wallet already holds 1.5 of it
	r, err := check(t, s, "upshift", other)
	if err != nil {
		t.Fatal(err)
	}
	amounts(t, r, "1000", "100.5", "200", "699.5")
	if len(r.Places) != 0 || len(r.AlsoSeen) != 1 || r.AlsoSeen[0].Wallet != second || r.AlsoSeen[0].Amount.String() != "2" {
		t.Errorf("places %+v, also seen %+v", r.Places, r.AlsoSeen)
	}
}

func TestWhatLinkedWalletsBorrowed(t *testing.T) {
	const one = 1_000_000_000_000
	// Without debts the vault claims 1000, and 699.5 of it is not shown.
	for name, tt := range map[string]struct {
		units, rate        int64
		borrowed, notShown string
	}{
		"nothing":                      {0, one, "0", "699.5"},
		"with interest":                {1000, 2 * one, "20", "719.5"},
		"a fraction is rounded up":     {1, one + 1, "0.02", "699.52"},
		"more than all that was found": {500000, one, "5000", "1000"},
	} {
		t.Run(name, func(t *testing.T) {
			s := upshift(t)
			borrow(s, usdc, tt.units, tt.rate)
			r, err := check(t, s, "upshift")
			if err != nil {
				t.Fatal(err)
			}
			amounts(t, r, "1000", "100.5", "200", tt.notShown)
			if r.Borrowed.String() != tt.borrowed || len(r.AlsoOwed) != 0 {
				t.Errorf("borrowed %s and %+v, want %s", r.Borrowed, r.AlsoOwed, tt.borrowed)
			}
		})
	}
}

func TestALoanInAnotherTokenIsShownWithoutAPrice(t *testing.T) {
	s := upshift(t)
	borrow(s, other, 1500, 1_000_000_000_000)
	r, err := check(t, s, "upshift")
	if err != nil {
		t.Fatal(err)
	}
	amounts(t, r, "1000", "100.5", "200", "699.5")
	if len(r.AlsoOwed) != 1 || r.AlsoOwed[0].Token.Symbol != "OTH" || r.AlsoOwed[0].Wallet != wallet || r.AlsoOwed[0].Amount.String() != "1.5" {
		t.Errorf("also owed: %+v", r.AlsoOwed)
	}
}

func TestAPoolRunningOtherCodeIsNotBelieved(t *testing.T) {
	s := upshift(t)
	s.Code[blendPools[1]] = xdr.Hash{9}
	if _, err := check(t, s, "upshift"); err == nil || !strings.Contains(err.Error(), "code we know") {
		t.Errorf("got %v", err)
	}
}

func TestAPositionThatAppearsMidwayFailsTheReport(t *testing.T) {
	one := map[uint32]*big.Int{1: big.NewInt(1)}
	b := &books{wallets: []*walletInPool{{pool: blendPools[0], wallet: wallet, owes: one, put: one}}}
	if _, _, err := b.owed(usdc); err == nil || !strings.Contains(err.Error(), "while we were reading") {
		t.Errorf("a loan: got %v", err)
	}
	if _, _, err := b.put(usdc, nil); err == nil || !strings.Contains(err.Error(), "while we were reading") {
		t.Errorf("a deposit: got %v", err)
	}
}

// A vault can name more wallets at any time, and what must be read within one ledger cannot grow with each of them.
func TestMoreWalletsDoNotAddToWhatMustBeReadAtOnce(t *testing.T) {
	kept := &books{reserves: []*poolToken{{}}}
	for range 4 * len(blendPools) {
		kept.wallets = append(kept.wallets, &walletInPool{})
	}
	moving, steady := kept.reads(chain.New("http://127.0.0.1:1", 0))
	if len(moving) != 1 || len(steady) != len(kept.wallets) {
		t.Fatalf("%d reads must land together and %d are asked around them", len(moving), len(steady))
	}
}
