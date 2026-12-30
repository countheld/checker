package reader

import (
	"context"
	"errors"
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
}

// findBlend returns the loans of the lenders that name a real Blend pool in their settings. It leaves the others out.
func findBlend(ctx context.Context, c *chain.Client, asset string, lenders []string) ([]*blendLoan, error) {
	if len(lenders) == 0 {
		return nil, nil
	}
	slices.Sort(lenders) // the same order every time
	var kept map[string]chain.Storage
	if err := c.All(ctx, c.Storage(&kept, lenders...)); err != nil {
		return nil, err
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
		loans = append(loans, &blendLoan{pool: pool, lender: lender, asset: asset})
		pools = append(pools, pool)
	}
	if len(pools) == 0 {
		return nil, nil
	}
	var code map[string]string
	if err := c.All(ctx, c.Code(&code, unique(pools)...)); err != nil {
		return nil, err
	}
	return slices.DeleteFunc(loans, func(l *blendLoan) bool { return code[l.pool] != blendPoolCode }), nil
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

// held works out how much of the asset the pool holds for the lender.
func (l *blendLoan) held() (*big.Int, error) {
	if len(l.borrowed) > 0 {
		return nil, errors.New("the lender has also borrowed from the pool, and we cannot read that yet")
	}
	units := new(big.Int)
	for _, part := range []map[uint32]*big.Int{l.lent, l.collateral} {
		if amount, ok := part[l.index]; ok {
			units.Add(units, amount)
		}
	}
	units.Mul(units, l.rate)
	return units.Quo(units, blendRate), nil
}
