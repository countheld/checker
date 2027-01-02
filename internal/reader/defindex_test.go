package reader

import (
	"encoding/hex"
	"math/big"
	"strings"
	"testing"

	"github.com/stellar/go-stellar-sdk/xdr"

	"github.com/countheld/checker/internal/fakerpc"
)

var (
	strategy1 = fakerpc.Contract(20)
	strategy2 = fakerpc.Contract(21)
	lendPool  = fakerpc.Contract(22)
)

// managed is what a DeFindex vault answers, with an amount for each of the two strategies.
func managed(idle, first, second int64) xdr.ScVal {
	part := func(strategy string, amount int64) xdr.ScVal {
		return fakerpc.Map(fakerpc.Symbol("amount"), fakerpc.Number(amount), fakerpc.Symbol("strategy_address"), fakerpc.Address(strategy))
	}
	return fakerpc.List(fakerpc.Map(
		fakerpc.Symbol("asset"), fakerpc.Address(usdc),
		fakerpc.Symbol("total_amount"), fakerpc.Number(idle+first+second),
		fakerpc.Symbol("strategy_allocations"), fakerpc.List(part(strategy1, first), part(strategy2, second)),
	))
}

func positions(supply, collateral, borrowed xdr.ScVal) xdr.ScVal {
	return fakerpc.Map(fakerpc.Symbol("supply"), supply, fakerpc.Symbol("collateral"), collateral, fakerpc.Symbol("liabilities"), borrowed)
}

func blendPool(s *fakerpc.Server) {
	raw, err := hex.DecodeString(blendPoolCode)
	if err != nil {
		panic(err)
	}
	s.Contracts[lendPool] = nil
	s.Code[lendPool] = xdr.Hash(raw)
}

// keeps is what a strategy that lends through the pool keeps: where it lends, and how many of the pool's units it owes
// all its holders together.
func keeps(owed int64) *xdr.ScMap {
	name := func(n string) xdr.ScVal { return fakerpc.List(fakerpc.Symbol(n)) }
	return fakerpc.Pairs(name("Config"), fakerpc.Map(fakerpc.Symbol("pool"), fakerpc.Address(lendPool)),
		name("Reserves"), fakerpc.Map(fakerpc.Symbol("total_b_tokens"), fakerpc.Number(owed)))
}

// defindex is a vault with 10.00 idle, 50.00 lent through Blend and 40.00 in a strategy we cannot check.
func defindex(t *testing.T) *fakerpc.Server {
	s := fakerpc.New(t)
	aToken(s, usdc, "USDC", 2)
	say(s, vault+" fetch_total_managed_funds", managed(1000, 5000, 4000))
	say(s, usdc+" balance "+vault, fakerpc.Number(1000))
	config := fakerpc.List(fakerpc.Symbol("Config"))
	s.Contracts[strategy1] = keeps(5000)
	s.Contracts[strategy2] = fakerpc.Pairs(config, fakerpc.Map(fakerpc.Symbol("target"), fakerpc.Address(other)))
	blendPool(s)
	strategyHolds(s, 5000)
	// 4000 units lent and 1000 as collateral of asset 1, each worth 1.0 now. The 777 are of another asset.
	say(s, lendPool+" get_positions "+strategy1, positions(
		fakerpc.Map(fakerpc.U32(0), fakerpc.Number(777), fakerpc.U32(1), fakerpc.Number(4000)),
		fakerpc.Map(fakerpc.U32(1), fakerpc.Number(1000)), fakerpc.Map()))
	reserve(s, 1_000_000_000_000)
	return s
}

// strategyHolds is what the strategy's own books say it holds for the vault.
func strategyHolds(s *fakerpc.Server, amount int64) {
	say(s, strategy1+" balance "+vault, fakerpc.Number(amount))
}

func reserve(s *fakerpc.Server, rate int64) {
	say(s, lendPool+" get_reserve "+usdc, fakerpc.Map(
		fakerpc.Symbol("config"), fakerpc.Map(fakerpc.Symbol("index"), fakerpc.U32(1)),
		fakerpc.Symbol("data"), fakerpc.Map(fakerpc.Symbol("b_rate"), fakerpc.Number(rate))))
}

func TestDefindex(t *testing.T) {
	for name, tt := range map[string]struct {
		change             func(*fakerpc.Server)
		inOthers, notShown string
		notFollowed        string // of the not shown, what was never looked for
	}{
		"lent through a real pool":                      {func(*fakerpc.Server) {}, "50", "40", "40"},
		"the pool holds more, for other vaults too":     {func(s *fakerpc.Server) { reserve(s, 3_000_000_000_000) }, "50", "40", "40"},
		"the pool holds less than the vault says":       {func(s *fakerpc.Server) { reserve(s, 500_000_000_000) }, "25", "65", "40"},
		"the pool has half the units the strategy owes": {func(s *fakerpc.Server) { s.Contracts[strategy1] = keeps(10000) }, "25", "65", "40"},
		"and each unit is worth more": {func(s *fakerpc.Server) {
			s.Contracts[strategy1] = keeps(10000)
			reserve(s, 3_000_000_000_000)
		}, "25", "65", "40"},
		"the pool has units to spare": {func(s *fakerpc.Server) { s.Contracts[strategy1] = keeps(4000) }, "50", "40", "40"},
		"what the strategy owes is read with the rest": {func(s *fakerpc.Server) {
			// The record changes after the first look, which takes three requests.
			s.Ledger = func(request int) uint32 {
				if request == 4 {
					s.Contracts[strategy1] = keeps(10000)
				}
				return 100
			}
		}, "25", "65", "40"},
		// A vault's word for its part is not enough: it could claim what a shared strategy holds for someone else.
		"the strategy has less for the vault than the vault says": {func(s *fakerpc.Server) { strategyHolds(s, 2000) }, "20", "70", "40"},
		"the strategy has nothing for the vault":                  {func(s *fakerpc.Server) { strategyHolds(s, 0) }, "0", "90", "40"},
		"the strategy has more for the vault than the vault says": {func(s *fakerpc.Server) { strategyHolds(s, 9000) }, "50", "40", "40"},
		"a strategy that keeps no record of what it owes": {func(s *fakerpc.Server) {
			s.Contracts[strategy1] = fakerpc.Pairs(fakerpc.List(fakerpc.Symbol("Config")),
				fakerpc.Map(fakerpc.Symbol("pool"), fakerpc.Address(lendPool)))
		}, "0", "90", "90"},
		"a contract that only looks like a pool": {func(s *fakerpc.Server) { delete(s.Code, lendPool) }, "0", "90", "90"},
		"a strategy that keeps no settings":      {func(s *fakerpc.Server) { s.Contracts[strategy1] = nil }, "0", "90", "90"},
		"the pool has nothing for the strategy": {func(s *fakerpc.Server) {
			say(s, lendPool+" get_positions "+strategy1, positions(fakerpc.Map(), fakerpc.Map(), fakerpc.Map()))
		}, "0", "90", "40"},
	} {
		t.Run(name, func(t *testing.T) {
			s := defindex(t)
			tt.change(s)
			r, err := check(t, s, "defindex")
			if err != nil {
				t.Fatal(err)
			}
			amounts(t, r, "100", "10", "0", tt.notShown)
			if r.InOthers.String() != tt.inOthers {
				t.Errorf("in other contracts: got %s, want %s", r.InOthers, tt.inOthers)
			}
			unchecked := new(big.Int)
			for _, n := range r.NotFollowed {
				unchecked.Add(unchecked, n.Amount.Units)
			}
			if got := r.Asset.Of(unchecked).String(); got != tt.notFollowed {
				t.Errorf("not followed: got %s, want %s", got, tt.notFollowed)
			}
		})
	}
}

func TestDefindexWithAllMoneyIdle(t *testing.T) {
	s := defindex(t)
	say(s, vault+" fetch_total_managed_funds", managed(1000, 0, 0))
	r, err := check(t, s, "defindex")
	if err != nil {
		t.Fatal(err)
	}
	amounts(t, r, "10", "10", "0", "0")
	if r.Places == nil || len(r.Places) != 0 {
		t.Errorf("places: %v, want an empty list", r.Places)
	}
}

func TestDefindexRefusesWhatItDoesNotUnderstand(t *testing.T) {
	for want, change := range map[string]func(*fakerpc.Server){
		"also borrowed": func(s *fakerpc.Server) {
			say(s, lendPool+" get_positions "+strategy1, positions(fakerpc.Map(), fakerpc.Map(), fakerpc.Map(fakerpc.U32(1), fakerpc.Number(1))))
		},
		"holds 2 tokens": func(s *fakerpc.Server) {
			say(s, vault+" fetch_total_managed_funds", fakerpc.List(fakerpc.Map(), fakerpc.Map()))
		},
		"total_amount": func(s *fakerpc.Server) {
			say(s, vault+" fetch_total_managed_funds", fakerpc.List(fakerpc.Map(fakerpc.Symbol("asset"), fakerpc.Address(usdc))))
		},
		"b_rate": func(s *fakerpc.Server) {
			say(s, lendPool+" get_reserve "+usdc, fakerpc.Map(
				fakerpc.Symbol("config"), fakerpc.Map(fakerpc.Symbol("index"), fakerpc.U32(1)), fakerpc.Symbol("data"), fakerpc.Map()))
		},
		"collateral": func(s *fakerpc.Server) {
			say(s, lendPool+" get_positions "+strategy1, fakerpc.Map(fakerpc.Symbol("supply"), fakerpc.Map()))
		},
		"was not found": func(s *fakerpc.Server) { delete(s.Contracts, lendPool) },
	} {
		s := defindex(t)
		change(s)
		if _, err := check(t, s, "defindex"); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("got %v, want an error with %q", err, want)
		}
	}
}
