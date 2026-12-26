package reader

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"time"

	"github.com/countheld/registry"

	"github.com/countheld/checker/internal/chain"
	"github.com/countheld/checker/internal/report"
)

// loan is one pool's loan, as the pool's own contract keeps it.
type loan struct {
	owed *big.Int
	ends time.Time
}

// findDefa reads DeFa's invoice pools. One contract counts for all the pools and lists them; each pool keeps its own
// loan. The money is lent out, so there is no wallet to look in.
func findDefa(ctx context.Context, c *chain.Client, v registry.Vault) (*found, error) {
	var kept map[string]chain.Storage
	if err := c.All(ctx, c.Storage(&kept, v.Contract)); err != nil {
		return nil, err
	}
	counter := kept[v.Contract]
	pools, err := counter.Keys("AllowedPool")
	if err != nil {
		return nil, err
	}
	state, err := counter.Fields("State")
	if err != nil {
		return nil, err
	}
	repaid, err := state.Number("repaid_amount_overall")
	if err != nil {
		return nil, err
	}
	if len(pools) == 0 {
		return nil, errors.New("the contract lists no pools")
	}
	if err := c.All(ctx, c.Storage(&kept, pools...)); err != nil {
		return nil, err
	}

	at := &found{holders: []string{v.Contract}, wallets: []string{}}
	at.claim = c.Number(&at.claimed, v.Contract, "get_active_tvl")
	var loans []loan
	for _, pool := range pools {
		asset, l, err := readPool(kept[pool])
		if err != nil {
			return nil, fmt.Errorf("pool %s: %w", pool, err)
		}
		if asset == "" {
			continue // the pool was never opened
		}
		if at.asset == "" {
			at.asset = asset
		}
		if asset != at.asset {
			return nil, fmt.Errorf("pool %s lends a different token from the others", pool)
		}
		at.holders = append(at.holders, pool)
		loans = append(loans, l)
	}
	if at.asset == "" {
		return nil, errors.New("no pool has been opened")
	}
	at.loans = func(now time.Time, asset report.Token) (*report.Loans, error) {
		return addUp(loans, repaid, now, asset), nil
	}
	return at, nil
}

// readPool returns the token a pool lends and its loan. The token is empty for a pool that was never opened.
func readPool(pool chain.Storage) (asset string, l loan, err error) {
	l.owed = new(big.Int)
	if !pool.Has("UsdcToken") {
		return "", l, nil
	}
	if asset, err = pool.Address("UsdcToken"); err != nil {
		return "", l, err
	}
	if !pool.Has("AmountRaised") {
		return asset, l, nil // open, but nothing came in
	}
	if l.owed, err = pool.Number("PrincipleToRepay"); err != nil {
		return "", l, err
	}
	l.ends, err = pool.Time("PoolEndTime")
	return asset, l, err
}

func addUp(loans []loan, repaid *big.Int, now time.Time, asset report.Token) *report.Loans {
	owed, late := new(big.Int), new(big.Int)
	total := &report.Loans{Repaid: asset.Of(repaid)}
	for _, l := range loans {
		if l.owed.Sign() <= 0 {
			continue
		}
		total.Owing++
		owed.Add(owed, l.owed)
		if now.After(l.ends) {
			total.PastEnd++
			late.Add(late, l.owed)
		}
	}
	total.Owed, total.PastEndOwed = asset.Of(owed), asset.Of(late)
	return total
}
