package reader

import (
	"encoding/hex"
	"math/big"
	"strings"
	"testing"

	"github.com/stellar/go-stellar-sdk/xdr"

	"github.com/countheld/checker/internal/fakerpc"
)

// lendingPools puts the pools that wallets are asked about on the fake chain, with nothing owed.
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
		fakerpc.Map(fakerpc.Symbol("d_rate"), fakerpc.Number(rate))))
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

func TestALoanThatAppearsMidwayFailsTheReport(t *testing.T) {
	d := &debts{wallets: []*walletInPool{{pool: blendPools[0], wallet: wallet, owes: map[uint32]*big.Int{1: big.NewInt(1)}}}}
	if _, _, err := d.owed(usdc); err == nil || !strings.Contains(err.Error(), "while we were reading") {
		t.Errorf("got %v", err)
	}
}
