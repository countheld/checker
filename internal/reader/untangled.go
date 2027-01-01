package reader

import (
	"context"
	"errors"
	"math/big"

	"github.com/countheld/registry"

	"github.com/countheld/checker/internal/chain"
)

// findUntangled reads Untangled's curator vault. The contract keeps the address of one wallet, its treasury, and its
// total as one number.
func findUntangled(ctx context.Context, c *chain.Client, v registry.Vault) (*found, error) {
	at := &found{holders: []string{v.Contract}}
	at.claim = c.Number(&at.claimed, v.Contract, "total_assets")
	var kept map[string]chain.Storage
	if err := c.All(ctx, c.Storage(&kept, v.Contract)); err != nil {
		return nil, err
	}
	var err error
	if at.asset, err = kept[v.Contract].Address("AssetAddress"); err != nil {
		return nil, err
	}
	treasury, err := kept[v.Contract].Address("Treasury")
	if err != nil {
		return nil, err
	}
	// The date of the total comes from when the contract was written, which holds only while the total is kept there.
	if !kept[v.Contract].Has("TotalAssets") {
		return nil, errors.New("the contract no longer keeps its total as TotalAssets")
	}
	at.wallets = unique([]string{treasury}, v.Contract)
	at.byHand = untangledByHand(c, v.Contract, func() *big.Int { return at.claimed })
	// What the treasury has approved is an amount, so it is read at the same moment as the others.
	from, err := chain.AddressValue(treasury)
	if err != nil {
		return nil, err
	}
	spender, err := chain.AddressValue(v.Contract)
	if err != nil {
		return nil, err
	}
	var approved *big.Int
	at.reads = []chain.Read{c.Number(&approved, at.asset, "allowance", from, spender)}
	at.powers = untangledPowers(c, v.Contract, func() *big.Int { return approved })
	return at, nil
}
