package reader

import (
	"context"

	"github.com/countheld/registry"

	"github.com/countheld/checker/internal/chain"
)

// findUpshift reads a vault that runs Upshift's Stellar code. The contract lists every place it may send money to,
// which it calls subaccounts.
func findUpshift(ctx context.Context, c *chain.Client, v registry.Vault) (*found, error) {
	at := &found{holders: []string{v.Contract}, wallets: []string{}}
	at.claim = c.Number(&at.claimed, v.Contract, "total_assets")
	var subaccounts []string
	err := c.All(ctx,
		c.Address(&at.asset, v.Contract, "query_asset"),
		c.Addresses(&subaccounts, v.Contract, "get_subaccounts"),
	)
	if err != nil {
		return nil, err
	}
	at.wallets = unique(subaccounts, v.Contract)
	at.powers = upshiftPowers(c, v.Contract)
	at.byHand, err = upshiftByHand(ctx, c, v.Contract)
	return at, err
}
