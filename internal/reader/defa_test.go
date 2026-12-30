package reader

import (
	"strings"
	"testing"

	"github.com/stellar/go-stellar-sdk/xdr"

	"github.com/countheld/checker/internal/fakerpc"
)

func pool(asset string, owed int64, ends uint64) *xdr.ScMap {
	name := func(n string) xdr.ScVal { return fakerpc.List(fakerpc.Symbol(n)) }
	return fakerpc.Pairs(name("UsdcToken"), fakerpc.Address(asset), name("AmountRaised"), fakerpc.Number(owed),
		name("PrincipleToRepay"), fakerpc.Number(owed), name("PoolEndTime"), fakerpc.U64(ends))
}

func defa(t *testing.T) *fakerpc.Server {
	s := fakerpc.New(t)
	aToken(s, usdc, "USDC", 2)
	aToken(s, other, "OTH", 2)
	name := func(n string) xdr.ScVal { return fakerpc.List(fakerpc.Symbol(n)) }
	pools := []xdr.ScVal{}
	for _, p := range []string{pool1, pool2, pool3, pool4} {
		pools = append(pools, fakerpc.Address(p), fakerpc.U32(1))
	}
	s.Contracts[vault] = fakerpc.Pairs(name("AllowedPool"), fakerpc.Map(pools...),
		name("State"), fakerpc.Map(fakerpc.Symbol("repaid_amount_overall"), fakerpc.Number(300)))
	s.Contracts[pool1] = pool(usdc, 1000, 1_700_000_000)                         // past its end
	s.Contracts[pool2] = pool(usdc, 2000, 1_800_000_000)                         // ends right now, so not past it
	s.Contracts[pool3] = fakerpc.Pairs(name("UsdcToken"), fakerpc.Address(usdc)) // opened, nothing came in
	s.Contracts[pool4] = nil                                                     // never opened
	say(s, vault+" get_active_tvl", fakerpc.Number(3000))
	for _, p := range []string{vault, pool1, pool2} {
		say(s, usdc+" balance "+p, fakerpc.Number(0))
	}
	say(s, usdc+" balance "+pool3, fakerpc.Number(100))
	return s
}

func TestDefa(t *testing.T) {
	r, err := check(t, defa(t), "defa")
	if err != nil {
		t.Fatal(err)
	}
	amounts(t, r, "30", "1", "0", "29")
	l := r.Loans
	if l == nil || l.Owing != 2 || l.Owed.String() != "30" || l.PastEnd != 1 || l.PastEndOwed.String() != "10" || l.Repaid.String() != "3" {
		t.Errorf("loans: %+v", l)
	}
	if r.Wallets == nil {
		t.Error("the list of wallets must be empty, not missing")
	}
}

// changeAfterTheFirstLook changes the chain once the reader has learned which pools there are: that takes two requests.
func changeAfterTheFirstLook(s *fakerpc.Server, change func()) {
	s.Ledger = func(request int) uint32 {
		if request == 3 {
			change()
		}
		return 100
	}
}

func TestDefaLoansAreReadWithTheRest(t *testing.T) {
	s := defa(t)
	changeAfterTheFirstLook(s, func() { s.Contracts[pool1] = pool(usdc, 500, 1_700_000_000) })
	r, err := check(t, s, "defa")
	if err != nil {
		t.Fatal(err)
	}
	if r.Loans.Owed.String() != "25" || r.Loans.PastEndOwed.String() != "5" {
		t.Errorf("loans: %+v", r.Loans)
	}
}

func TestDefaFailsWhenThePoolsChangeMidway(t *testing.T) {
	name := func(n string) xdr.ScVal { return fakerpc.List(fakerpc.Symbol(n)) }
	for want, change := range map[string]func(*fakerpc.Server){
		"list of pools changed": func(s *fakerpc.Server) {
			s.Contracts[vault] = fakerpc.Pairs(name("AllowedPool"), fakerpc.Map(fakerpc.Address(pool1), fakerpc.U32(1)),
				name("State"), fakerpc.Map(fakerpc.Symbol("repaid_amount_overall"), fakerpc.Number(0)))
		},
		"pool opened": func(s *fakerpc.Server) { s.Contracts[pool4] = pool(usdc, 1, 1) },
	} {
		s := defa(t)
		changeAfterTheFirstLook(s, func() { change(s) })
		if _, err := check(t, s, "defa"); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("got %v, want an error with %q", err, want)
		}
	}
}

func TestDefaRepaidPoolOwesNothing(t *testing.T) {
	s := defa(t)
	s.Contracts[pool1] = pool(usdc, 0, 1_700_000_000)
	r, err := check(t, s, "defa")
	if err != nil {
		t.Fatal(err)
	}
	if r.Loans.Owing != 1 || r.Loans.PastEnd != 0 {
		t.Errorf("loans: %+v", r.Loans)
	}
}

func TestDefaRefusesWhatItDoesNotUnderstand(t *testing.T) {
	name := func(n string) xdr.ScVal { return fakerpc.List(fakerpc.Symbol(n)) }
	state := fakerpc.Map(fakerpc.Symbol("repaid_amount_overall"), fakerpc.Number(0))
	for want, change := range map[string]func(*fakerpc.Server){
		"different token": func(s *fakerpc.Server) { s.Contracts[pool2] = pool(other, 1, 1) },
		"PoolEndTime": func(s *fakerpc.Server) {
			s.Contracts[pool1] = fakerpc.Pairs(name("UsdcToken"), fakerpc.Address(usdc), name("AmountRaised"), fakerpc.Number(1),
				name("PrincipleToRepay"), fakerpc.Number(1))
		},
		"was not found": func(s *fakerpc.Server) { delete(s.Contracts, pool3) },
		"no pools": func(s *fakerpc.Server) {
			s.Contracts[vault] = fakerpc.Pairs(name("AllowedPool"), fakerpc.Map(), name("State"), state)
		},
		"no pool has been opened": func(s *fakerpc.Server) {
			s.Contracts[vault] = fakerpc.Pairs(name("AllowedPool"), fakerpc.Map(fakerpc.Address(pool4), fakerpc.U32(1)), name("State"), state)
		},
		"repaid_amount_overall": func(s *fakerpc.Server) {
			s.Contracts[vault] = fakerpc.Pairs(name("AllowedPool"), fakerpc.Map(fakerpc.Address(pool1), fakerpc.U32(1)), name("State"), fakerpc.Map())
		},
	} {
		s := defa(t)
		change(s)
		if _, err := check(t, s, "defa"); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("got %v, want an error with %q", err, want)
		}
	}
}
