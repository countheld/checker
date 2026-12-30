package reader

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"slices"

	"github.com/stellar/go-stellar-sdk/xdr"

	"github.com/countheld/checker/internal/chain"
)

// blendPoolCode is the code of a Blend V2 lending pool. Anyone can write a contract that says what they like, so we
// only believe a pool that runs this code. Asking Blend's factory is not enough: pools from its newer factory run the
// same code, and the older factory does not know them.
const blendPoolCode = "a41fc53d6753b6c04eb15b021c55052366a4c8e0e21bc72700f461264ec1350e"

// blendRate is what a pool's rates are multiplied by.
var blendRate = big.NewInt(1_000_000_000_000)

// blendLoan is what one contract lends through a Blend pool.
type blendLoan struct {
	pool, lender, asset string

	index            uint32 // the asset's number in the pool
	rate             *big.Int
	lent, collateral map[uint32]*big.Int // in the pool's own units, by asset number
	borrowed         map[uint32]*big.Int
	owed             *big.Int // the pool's units the lender records it owes all its holders together
}

// findBlend returns the loans of the lenders that name a real Blend pool in their settings and record what they owe
// their holders. It leaves the others out, because what is in a pool cannot be shared out without that record. The read
// it returns takes the records again, at the same moment as the pools' own books; it is nil when there are no loans.
func findBlend(ctx context.Context, c *chain.Client, asset string, lenders []string) ([]*blendLoan, chain.Read, error) {
	if len(lenders) == 0 {
		return nil, nil, nil
	}
	slices.Sort(lenders) // the same order every time
	var kept map[string]chain.Storage
	if err := c.All(ctx, c.Storage(&kept, lenders...)); err != nil {
		return nil, nil, err
	}
	var loans []*blendLoan
	var pools []string
	for _, lender := range lenders {
		config, err := kept[lender].Fields("Config")
		if err != nil {
			continue
		}
		pool, err := config.Address("pool")
		if err != nil {
			continue
		}
		loan := &blendLoan{pool: pool, lender: lender, asset: asset}
		if loan.record(kept[lender]) != nil {
			continue
		}
		loans = append(loans, loan)
		pools = append(pools, pool)
	}
	if len(pools) == 0 {
		return nil, nil, nil
	}
	var code map[string]string
	if err := c.All(ctx, c.Code(&code, unique(pools)...)); err != nil {
		return nil, nil, err
	}
	loans = slices.DeleteFunc(loans, func(l *blendLoan) bool { return code[l.pool] != blendPoolCode })
	if len(loans) == 0 {
		return nil, nil, nil
	}
	return loans, records(c, loans), nil
}

// records reads again what each lender says it owes its holders.
func records(c *chain.Client, loans []*blendLoan) chain.Read {
	lenders := make([]string, len(loans))
	for i, l := range loans {
		lenders[i] = l.lender
	}
	return func(ctx context.Context) (chain.Seen, error) {
		var kept map[string]chain.Storage
		seen, err := c.Storage(&kept, lenders...)(ctx)
		if err != nil {
			return seen, err
		}
		for _, l := range loans {
			if err := l.record(kept[l.lender]); err != nil {
				return seen, fmt.Errorf("what %s owes its holders: %w", l.lender, err)
			}
		}
		return seen, nil
	}
}

// record takes, from what the lender keeps, how many of the pool's units it owes all its holders together.
func (l *blendLoan) record(kept chain.Storage) error {
	reserves, err := kept.Fields("Reserves")
	if err != nil {
		return err
	}
	l.owed, err = reserves.Number("total_b_tokens")
	return err
}

// reads asks the pool what it holds for the lender, and what that is worth now.
func (l *blendLoan) reads(c *chain.Client) []chain.Read {
	return []chain.Read{
		func(ctx context.Context) (chain.Seen, error) {
			var positions chain.Storage
			seen, err := readPositions(c, &positions, l.pool, l.lender)(ctx)
			if err != nil {
				return seen, err
			}
			if l.lent, err = positions.ByNumber("supply"); err != nil {
				return seen, err
			}
			if l.collateral, err = positions.ByNumber("collateral"); err != nil {
				return seen, err
			}
			l.borrowed, err = positions.ByNumber("liabilities")
			return seen, err
		},
		func(ctx context.Context) (chain.Seen, error) {
			asset, err := chain.AddressValue(l.asset)
			if err != nil {
				return chain.Seen{}, err
			}
			return chain.Answer(c, &l.rate, l.decodeReserve, l.pool, "get_reserve", asset)(ctx)
		},
	}
}

// readPositions asks a pool what an address has lent to it and borrowed from it.
func readPositions(c *chain.Client, into *chain.Storage, pool, who string) chain.Read {
	return func(ctx context.Context) (chain.Seen, error) {
		address, err := chain.AddressValue(who)
		if err != nil {
			return chain.Seen{}, err
		}
		return chain.Answer(c, into, chain.Fields, pool, "get_positions", address)(ctx)
	}
}

// decodeReserve returns what one unit of the pool is worth, and keeps the asset's number.
func (l *blendLoan) decodeReserve(v xdr.ScVal) (*big.Int, error) {
	reserve, err := chain.Fields(v)
	if err != nil {
		return nil, err
	}
	config, err := reserve.Fields("config")
	if err != nil {
		return nil, err
	}
	index, err := config.Number("index")
	if err != nil {
		return nil, err
	}
	l.index = uint32(index.Uint64())
	data, err := reserve.Fields("data")
	if err != nil {
		return nil, err
	}
	return data.Number("b_rate")
}

// backs works out how much of one holder's part of the lender is really in the pool. The holders share what the lender
// put in, so when the pool has fewer units than the lender records, every part shrinks alike. It is also never more
// than all the pool holds for the lender.
func (l *blendLoan) backs(part *big.Int) (*big.Int, error) {
	if len(l.borrowed) > 0 {
		return nil, errors.New("the lender has also borrowed from the pool, and we cannot read that yet")
	}
	units := new(big.Int)
	for _, part := range []map[uint32]*big.Int{l.lent, l.collateral} {
		if amount, ok := part[l.index]; ok {
			units.Add(units, amount)
		}
	}
	if units.Cmp(l.owed) < 0 {
		part = new(big.Int).Mul(part, units)
		part.Quo(part, l.owed)
	}
	held := new(big.Int).Mul(units, l.rate)
	held.Quo(held, blendRate)
	if part.Cmp(held) < 0 {
		return part, nil
	}
	return held, nil
}
