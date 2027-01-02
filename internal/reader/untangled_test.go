package reader

import (
	"strings"
	"testing"

	"github.com/stellar/go-stellar-sdk/xdr"

	"github.com/countheld/checker/internal/fakerpc"
)

// untangledVault is a vault with 50.00 claimed, 40.00 of it in the treasury wallet.
func untangledVault(t *testing.T) *fakerpc.Server {
	s := fakerpc.New(t)
	aToken(s, usdc, "USDC", 2)
	name := func(n string) xdr.ScVal { return fakerpc.List(fakerpc.Symbol(n)) }
	s.Contracts[vault] = fakerpc.Pairs(name("AssetAddress"), fakerpc.Address(usdc), name("Treasury"), fakerpc.Address(wallet), name("TotalAssets"), fakerpc.Number(5000))
	say(s, vault+" total_assets", fakerpc.Number(5000))
	say(s, usdc+" balance "+vault, fakerpc.Number(0))
	say(s, usdc+" balance "+wallet, fakerpc.Number(4000))
	say(s, usdc+" allowance "+wallet+" "+vault, fakerpc.Number(0))
	lendingPools(s, wallet)
	return s
}

func TestUntangled(t *testing.T) {
	s := untangledVault(t)
	name := func(n string) xdr.ScVal { return fakerpc.List(fakerpc.Symbol(n)) }
	r, err := check(t, s, "untangled")
	if err != nil {
		t.Fatal(err)
	}
	amounts(t, r, "50", "0", "40", "10")

	s.Contracts[vault] = fakerpc.Pairs(name("AssetAddress"), fakerpc.Address(usdc))
	if _, err := check(t, s, "untangled"); err == nil || !strings.Contains(err.Error(), "Treasury") {
		t.Errorf("a vault with no treasury: got %v", err)
	}
	s.Contracts[vault] = fakerpc.Pairs(name("Treasury"), fakerpc.Address(wallet))
	if _, err := check(t, s, "untangled"); err == nil || !strings.Contains(err.Error(), "AssetAddress") {
		t.Errorf("a vault with no asset: got %v", err)
	}
}
