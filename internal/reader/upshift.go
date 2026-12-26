package reader

import (
	"context"

	"github.com/countheld/registry"

	"github.com/countheld/checker/internal/chain"
)

// findUpshift reads a vault that runs Upshift's Stellar code. The contract lists every place it may send money to,
// which it calls subaccounts.
func findUpshift(ctx context.Context, c *chain.Client, v registry.Vault) (found, error) {
	at := found{total: "total_assets", holders: []string{v.Contract}}
	var subaccounts []string
	err := c.All(ctx,
		c.Address(&at.asset, v.Contract, "query_asset"),
		c.Addresses(&subaccounts, v.Contract, "get_subaccounts"),
	)
	at.wallets = unique(subaccounts, v.Contract)
	return at, err
}
