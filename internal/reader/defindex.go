package reader

import (
	"context"
	"fmt"
	"math/big"

	"github.com/stellar/go-stellar-sdk/xdr"

	"github.com/countheld/registry"

	"github.com/countheld/checker/internal/chain"
)

// funds is what a DeFindex vault says it has.
type funds struct {
	asset string
	total *big.Int
	in    map[string]*big.Int // by strategy, the contracts that invest for the vault
}

// findDefindex reads a DeFindex vault. The vault adds up what it holds and what its strategies say they hold for it.
// A strategy that lends through Blend can be checked against the pool's own books. Money in any other kind of
// strategy stays under "not shown", because only the vault's side says it is there.
func findDefindex(ctx context.Context, c *chain.Client, v registry.Vault) (*found, error) {
	const function = "fetch_total_managed_funds"
	var says funds
	if err := c.All(ctx, chain.Answer(c, &says, decodeFunds, v.Contract, function)); err != nil {
		return nil, err
	}
	at := &found{asset: says.asset, holders: []string{v.Contract}, wallets: []string{}}
	at.claim = func(ctx context.Context) (chain.Seen, error) {
		seen, err := chain.Answer(c, &says, decodeFunds, v.Contract, function)(ctx)
		at.claimed = says.total
		return seen, err
	}
	var strategies []string
	for strategy, amount := range says.in {
		if amount.Sign() > 0 {
			strategies = append(strategies, strategy)
		}
	}
	lent, err := findBlend(ctx, c, says.asset, strategies)
	if err != nil {
		return nil, err
	}
	for _, l := range lent {
		at.places = append(at.places, place{contract: l.pool, reads: l.reads(c), held: func() (*big.Int, error) {
			held, err := l.held()
			if err != nil {
				return nil, err
			}
			// Several vaults can share a strategy, so the pool may hold more for it than this vault's part.
			if part, ok := says.in[l.lender]; !ok {
				return new(big.Int), nil
			} else if part.Cmp(held) < 0 {
				return part, nil
			}
			return held, nil
		}})
	}
	return at, nil
}

func decodeFunds(v xdr.ScVal) (funds, error) {
	assets, err := chain.List(v)
	if err != nil {
		return funds{}, err
	}
	if len(assets) != 1 {
		return funds{}, fmt.Errorf("the vault holds %d tokens, and we can read only vaults with one", len(assets))
	}
	fields, err := chain.Fields(assets[0])
	if err != nil {
		return funds{}, err
	}
	f := funds{in: map[string]*big.Int{}}
	if f.asset, err = fields.Address("asset"); err != nil {
		return funds{}, err
	}
	if f.total, err = fields.Number("total_amount"); err != nil {
		return funds{}, err
	}
	parts, err := fields.List("strategy_allocations")
	if err != nil {
		return funds{}, err
	}
	for _, part := range parts {
		fields, err := chain.Fields(part)
		if err != nil {
			return funds{}, err
		}
		strategy, err := fields.Address("strategy_address")
		if err != nil {
			return funds{}, err
		}
		if f.in[strategy], err = fields.Number("amount"); err != nil {
			return funds{}, err
		}
	}
	return f, nil
}
