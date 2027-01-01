package reader

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"slices"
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
// loan. The money is lent out to borrowers, so there is no wallet to count. A pool also names a treasury account, which
// insurance is paid in from. It does not record lent money as kept there, so it is not counted.
func findDefa(ctx context.Context, c *chain.Client, v registry.Vault) (*found, error) {
	var counter, kept map[string]chain.Storage
	countRead := c.Storage(&counter, v.Contract)
	if err := c.All(ctx, countRead); err != nil {
		return nil, err
	}
	pools, err := counter[v.Contract].Keys("AllowedPool")
	if err != nil {
		return nil, err
	}
	if len(pools) == 0 {
		return nil, errors.New("the contract lists no pools")
	}
	poolsRead := c.Storage(&kept, pools...)
	if err := c.All(ctx, poolsRead); err != nil {
		return nil, err
	}

	at := &found{holders: []string{v.Contract}, wallets: []string{}}
	at.claim = c.Number(&at.claimed, v.Contract, "get_active_tvl")
	at.powers = defaPowers(c, v.Contract)
	for _, pool := range pools {
		asset, _, err := readPool(kept[pool])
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
	}
	if at.asset == "" {
		return nil, errors.New("no pool has been opened")
	}
	// That was a first look, to learn which pools to ask. The loans are read again with the claim and the balances.
	at.reads = []chain.Read{countRead, poolsRead}
	at.loans = func(now time.Time, asset report.Token) (*report.Loans, error) {
		listed, err := counter[v.Contract].Keys("AllowedPool")
		if err != nil {
			return nil, err
		}
		if !slices.Equal(listed, pools) {
			return nil, errors.New("the list of pools changed while we were reading")
		}
		state, err := counter[v.Contract].Fields("State")
		if err != nil {
			return nil, err
		}
		repaid, err := state.Number("repaid_amount_overall")
		if err != nil {
			return nil, err
		}
		var loans []loan
		for _, pool := range pools {
			asset, l, err := readPool(kept[pool])
			if err != nil {
				return nil, fmt.Errorf("pool %s: %w", pool, err)
			}
			if asset != "" && !slices.Contains(at.holders, pool) {
				return nil, errors.New("a pool opened while we were reading")
			}
			loans = append(loans, l)
		}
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
