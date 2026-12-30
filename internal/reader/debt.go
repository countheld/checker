package reader

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"slices"

	"github.com/stellar/go-stellar-sdk/xdr"

	"github.com/countheld/checker/internal/chain"
	"github.com/countheld/checker/internal/report"
)

// blendPools are the pools a linked wallet is asked about. The network cannot list what an account owes, so the checker
// has to know where to ask. A loan anywhere else is not seen, and the README says so.
var blendPools = []string{
	"CAJJZSGMMM3PD7N33TAPHGBUGTB43OC73HVIK2L2G6BNGGGYOSSYBXBD", // Fixed
	"CBAKAZUEJBAFA2DCGBRS2WKJT3FNIMJBHTFL76AY7XMAVEINQNNIQWAO", // Fixed v2.1
	"CCCCIQSDILITHMM7PBSLVDT5MISSY7R26MNZXCX4H7J5JQ5FPIYOGYFS", // YieldBlox
}

// debts is what the linked wallets owe those pools.
type debts struct {
	wallets  []*walletInPool
	reserves []*owedToken // the tokens some wallet owes
}

// walletInPool is what one wallet owes one pool, by the number of the asset, in the pool's own units.
type walletInPool struct {
	pool, wallet string
	owes         map[uint32]*big.Int
}

// owedToken is one token that some wallet owes one pool.
type owedToken struct {
	pool  string
	index uint32
	token report.Token
	rate  *big.Int // what one unit of debt is worth
}

// findDebts takes a first look, to learn which tokens are owed and need a rate. The amounts are read again later, at
// the same moment as everything else.
func findDebts(ctx context.Context, c *chain.Client, wallets []string) (*debts, error) {
	d := &debts{}
	if len(wallets) == 0 {
		return d, nil
	}
	var code map[string]string
	reads := []chain.Read{c.Code(&code, blendPools...)}
	for _, pool := range blendPools {
		for _, wallet := range wallets {
			in := &walletInPool{pool: pool, wallet: wallet}
			d.wallets = append(d.wallets, in)
			reads = append(reads, in.read(c))
		}
	}
	if err := c.All(ctx, reads...); err != nil {
		return nil, err
	}
	for _, pool := range blendPools {
		if code[pool] != blendPoolCode {
			return nil, fmt.Errorf("the pool %s does not run the code we know", pool)
		}
		if err := d.findReserves(ctx, c, pool); err != nil {
			return nil, err
		}
	}
	return d, nil
}

// findReserves looks up the tokens that are owed to the pool.
func (d *debts) findReserves(ctx context.Context, c *chain.Client, pool string) error {
	var owed []uint32
	for _, in := range d.wallets {
		if in.pool == pool {
			owed = append(owed, in.indexes()...)
		}
	}
	if len(owed) == 0 {
		return nil
	}
	slices.Sort(owed)
	var assets []string
	if err := c.All(ctx, c.Addresses(&assets, pool, "get_reserve_list")); err != nil {
		return err
	}
	for _, index := range slices.Compact(owed) {
		if int(index) >= len(assets) {
			return fmt.Errorf("the pool %s has no asset number %d", pool, index)
		}
		r := &owedToken{pool: pool, index: index}
		if err := c.All(ctx, describe(c, assets[index], &r.token)...); err != nil {
			return err
		}
		d.reserves = append(d.reserves, r)
	}
	return nil
}

// reads asks again what each wallet owes, and what that is worth now.
func (d *debts) reads(c *chain.Client) []chain.Read {
	var reads []chain.Read
	for _, in := range d.wallets {
		reads = append(reads, in.read(c))
	}
	for _, r := range d.reserves {
		reads = append(reads, r.read(c))
	}
	return reads
}

// owed adds up the debts in the vault's own asset, and lists the debts in other tokens.
func (d *debts) owed(asset string) (*big.Int, []report.Holding, error) {
	total := new(big.Int)
	others := []report.Holding{}
	for _, in := range d.wallets {
		for _, index := range in.indexes() {
			at := slices.IndexFunc(d.reserves, func(r *owedToken) bool { return r.pool == in.pool && r.index == index })
			if at < 0 {
				return nil, nil, errors.New("a linked wallet borrowed while we were reading")
			}
			r := d.reserves[at]
			amount := r.amount(in.owes[index])
			if r.token.Contract == asset {
				total.Add(total, amount)
			} else {
				others = append(others, report.Holding{Token: r.token, Wallet: in.wallet, Amount: r.token.Of(amount)})
			}
		}
	}
	return total, others, nil
}

// indexes are the numbers of the assets the wallet owes, in order.
func (in *walletInPool) indexes() []uint32 {
	var indexes []uint32
	for index, units := range in.owes {
		if units.Sign() > 0 {
			indexes = append(indexes, index)
		}
	}
	slices.Sort(indexes)
	return indexes
}

func (in *walletInPool) read(c *chain.Client) chain.Read {
	return func(ctx context.Context) (chain.Seen, error) {
		var positions chain.Storage
		seen, err := readPositions(c, &positions, in.pool, in.wallet)(ctx)
		if err != nil {
			return seen, err
		}
		in.owes, err = positions.ByNumber("liabilities")
		return seen, err
	}
}

func (r *owedToken) read(c *chain.Client) chain.Read {
	return func(ctx context.Context) (chain.Seen, error) {
		asset, err := chain.AddressValue(r.token.Contract)
		if err != nil {
			return chain.Seen{}, err
		}
		return chain.Answer(c, &r.rate, debtRate, r.pool, "get_reserve", asset)(ctx)
	}
}

// amount is what the units of debt come to. It rounds up, so a debt is never shown as smaller than it is.
func (r *owedToken) amount(units *big.Int) *big.Int {
	n := new(big.Int).Mul(units, r.rate)
	n.Add(n, new(big.Int).Sub(blendRate, big.NewInt(1)))
	return n.Quo(n, blendRate)
}

// debtRate is what one unit of debt in the reserve is worth.
func debtRate(v xdr.ScVal) (*big.Int, error) {
	fields, err := chain.Fields(v)
	if err != nil {
		return nil, err
	}
	data, err := fields.Fields("data")
	if err != nil {
		return nil, err
	}
	return data.Number("d_rate")
}
