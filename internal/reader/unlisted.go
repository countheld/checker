package reader

import (
	"context"
	"slices"

	"github.com/countheld/registry"

	"github.com/countheld/checker/internal/chain"
	"github.com/countheld/checker/internal/report"
)

// nativeCoin is the contract of XLM on mainnet. Accounts are sent it to pay their fees.
const nativeCoin = "CAS3J7GYLGXMF6TDJBBYYSE3HQ6BBSMLNUQ34T6TZMYMW2EVH34XOWMA"

// unlisted are the tokens that arrived at a linked wallet lately and that nobody has looked at: not the vault's asset
// or its own shares, not the coin that pays fees, and not named in the entry.
func unlisted(ctx context.Context, c *chain.Client, v registry.Vault, asset string, wallets []string, upTo uint32) ([]report.Arrival, error) {
	found := []report.Arrival{}
	if len(wallets) == 0 {
		return found, nil
	}
	arrived, err := c.Arrivals(ctx, wallets, upTo)
	if err != nil {
		return nil, err
	}
	known := append(slices.Clone(v.WalletTokens), asset, v.Contract, nativeCoin)
	for _, a := range arrived {
		if !slices.Contains(known, a.Token) {
			found = append(found, report.Arrival(a))
		}
	}
	return found, nil
}
