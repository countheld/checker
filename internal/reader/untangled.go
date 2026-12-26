package reader

import (
	"context"

	"github.com/countheld/registry"

	"github.com/countheld/checker/internal/chain"
)

// findUntangled reads Untangled's curator vault. The contract keeps the address of one wallet, its treasury.
func findUntangled(ctx context.Context, c *chain.Client, v registry.Vault) (found, error) {
	at := found{total: "total_assets", holders: []string{v.Contract}}
	var kept map[string]chain.Storage
	if err := c.All(ctx, c.Storage(&kept, v.Contract)); err != nil {
		return found{}, err
	}
	var err error
	if at.asset, err = kept[v.Contract].Address("AssetAddress"); err != nil {
		return found{}, err
	}
	treasury, err := kept[v.Contract].Address("Treasury")
	if err != nil {
		return found{}, err
	}
	at.wallets = unique([]string{treasury}, v.Contract)
	return at, nil
}
