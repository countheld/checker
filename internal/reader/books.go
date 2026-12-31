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

// blendPools are the pools a linked wallet is asked about. The network cannot list where an account has money or owes
// it, so the checker has to know where to ask. A loan or a deposit anywhere else is not seen, and the README says so.
var blendPools = []string{
	"CAJJZSGMMM3PD7N33TAPHGBUGTB43OC73HVIK2L2G6BNGGGYOSSYBXBD", // Fixed
	"CBAKAZUEJBAFA2DCGBRS2WKJT3FNIMJBHTFL76AY7XMAVEINQNNIQWAO", // Fixed v2.1
	"CCCCIQSDILITHMM7PBSLVDT5MISSY7R26MNZXCX4H7J5JQ5FPIYOGYFS", // YieldBlox
}

// books is what those pools' own books say about the linked wallets: what they have put in and what they owe.
type books struct {
	wallets  []*walletInPool
	reserves []*poolToken // the tokens some wallet has put in or owes
}

// walletInPool is one wallet's place in one pool, by the number of the asset, in the pool's own units.
type walletInPool struct {
	pool, wallet string
	put, owes    map[uint32]*big.Int
}

// poolToken is one token that some wallet has put into one pool or owes it.
type poolToken struct {
	pool  string
	index uint32
	token report.Token
	rates rates
}

// rates are what one unit of a deposit and one unit of a debt are worth.
type rates struct{ put, owed *big.Int }

// deposit is what one pool holds of the vault's own asset for the linked wallets.
type deposit struct {
	pool   string
	amount *big.Int
}

// findBooks takes a first look, to learn which tokens are in play and need a rate. The amounts are read again
// later, at the same moment as everything else.
func findBooks(ctx context.Context, c *chain.Client, wallets []string) (*books, error) {
	b := &books{}
	if len(wallets) == 0 {
		return b, nil
	}
	var code map[string]string
	reads := []chain.Read{c.Code(&code, blendPools...)}
	for _, pool := range blendPools {
		for _, wallet := range wallets {
			in := &walletInPool{pool: pool, wallet: wallet}
			b.wallets = append(b.wallets, in)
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
		if err := b.findReserves(ctx, c, pool); err != nil {
			return nil, err
		}
	}
	return b, nil
}

// findReserves looks up the tokens that wallets have in the pool or owe it.
func (b *books) findReserves(ctx context.Context, c *chain.Client, pool string) error {
	var used []uint32
	for _, in := range b.wallets {
		if in.pool == pool {
			used = append(append(used, indexes(in.put)...), indexes(in.owes)...)
		}
	}
	if len(used) == 0 {
		return nil
	}
	slices.Sort(used)
	var assets []string
	if err := c.All(ctx, c.Addresses(&assets, pool, "get_reserve_list")); err != nil {
		return err
	}
	for _, index := range slices.Compact(used) {
		if int(index) >= len(assets) {
			return fmt.Errorf("the pool %s has no asset number %d", pool, index)
		}
		r := &poolToken{pool: pool, index: index}
		if err := c.All(ctx, describe(c, assets[index], &r.token)...); err != nil {
			return err
		}
		b.reserves = append(b.reserves, r)
	}
	return nil
}

// reads asks again what each wallet has and owes, and what that is worth now. The pools' rates are moving: they grow
// with every ledger. What a wallet has is steady: it changes only when somebody acts.
func (b *books) reads(c *chain.Client) (moving, steady []chain.Read) {
	for _, in := range b.wallets {
		steady = append(steady, in.read(c))
	}
	for _, r := range b.reserves {
		moving = append(moving, r.read(c))
	}
	return moving, steady
}

// owed adds up the debts in the vault's own asset, and lists the debts in other tokens. It rounds up, so a debt is
// never shown as smaller than it is.
func (b *books) owed(asset string) (*big.Int, []report.Holding, error) {
	total := new(big.Int)
	others := []report.Holding{}
	for _, in := range b.wallets {
		for _, index := range indexes(in.owes) {
			r, err := b.reserve(in.pool, index)
			if err != nil {
				return nil, nil, err
			}
			amount := worth(in.owes[index], r.rates.owed, new(big.Int).Sub(blendRate, big.NewInt(1)))
			if r.token.Contract == asset {
				total.Add(total, amount)
			} else {
				others = hold(others, r.token, in.wallet, amount)
			}
		}
	}
	return total, others, nil
}

// put lists what each pool holds of the vault's own asset for the wallets, and adds the other tokens they have put in
// to seen. It rounds down, so nothing is shown as larger than it is.
func (b *books) put(asset string, seen []report.Holding) ([]deposit, []report.Holding, error) {
	var deposits []deposit
	for _, in := range b.wallets {
		for _, index := range indexes(in.put) {
			r, err := b.reserve(in.pool, index)
			if err != nil {
				return nil, nil, err
			}
			amount := worth(in.put[index], r.rates.put, new(big.Int))
			switch {
			case amount.Sign() == 0:
			case r.token.Contract != asset:
				seen = hold(seen, r.token, in.wallet, amount)
			case len(deposits) > 0 && deposits[len(deposits)-1].pool == in.pool: // the wallets of a pool come together
				deposits[len(deposits)-1].amount.Add(deposits[len(deposits)-1].amount, amount)
			default:
				deposits = append(deposits, deposit{pool: in.pool, amount: amount})
			}
		}
	}
	return deposits, seen, nil
}

// reserve finds a token that the first look found.
func (b *books) reserve(pool string, index uint32) (*poolToken, error) {
	at := slices.IndexFunc(b.reserves, func(r *poolToken) bool { return r.pool == pool && r.index == index })
	if at < 0 {
		return nil, errors.New("a linked wallet's place in a pool changed while we were reading")
	}
	return b.reserves[at], nil
}

// hold adds an amount of a token to what a wallet already has of it.
func hold(holdings []report.Holding, token report.Token, wallet string, units *big.Int) []report.Holding {
	for i, h := range holdings {
		if h.Token.Contract == token.Contract && h.Wallet == wallet {
			holdings[i].Amount = token.Of(new(big.Int).Add(h.Amount.Units, units))
			return holdings
		}
	}
	return append(holdings, report.Holding{Token: token, Wallet: wallet, Amount: token.Of(units)})
}

// worth is what units come to at a rate. round is added before the pool's scale is divided away.
func worth(units, rate, round *big.Int) *big.Int {
	n := new(big.Int).Mul(units, rate)
	n.Add(n, round)
	return n.Quo(n, blendRate)
}

// indexes are the numbers of the assets with an amount, in order.
func indexes(amounts map[uint32]*big.Int) []uint32 {
	var found []uint32
	for index, units := range amounts {
		if units.Sign() > 0 {
			found = append(found, index)
		}
	}
	slices.Sort(found)
	return found
}

func (in *walletInPool) read(c *chain.Client) chain.Read {
	return func(ctx context.Context) (chain.Seen, error) {
		var kept chain.Storage
		seen, err := readPositions(c, &kept, in.pool, in.wallet)(ctx)
		if err != nil {
			return seen, err
		}
		if in.owes, err = kept.ByNumber("liabilities"); err != nil {
			return seen, err
		}
		// A deposit is the wallet's whether or not it also backs a loan.
		in.put = map[uint32]*big.Int{}
		for _, name := range []string{"supply", "collateral"} {
			part, err := kept.ByNumber(name)
			if err != nil {
				return seen, err
			}
			for index, units := range part {
				if in.put[index] == nil {
					in.put[index] = new(big.Int)
				}
				in.put[index].Add(in.put[index], units)
			}
		}
		return seen, nil
	}
}

func (r *poolToken) read(c *chain.Client) chain.Read {
	return func(ctx context.Context) (chain.Seen, error) {
		asset, err := chain.AddressValue(r.token.Contract)
		if err != nil {
			return chain.Seen{}, err
		}
		return chain.Answer(c, &r.rates, reserveRates, r.pool, "get_reserve", asset)(ctx)
	}
}

// reserveRates are what one unit of each kind in the reserve is worth.
func reserveRates(v xdr.ScVal) (rates, error) {
	fields, err := chain.Fields(v)
	if err != nil {
		return rates{}, err
	}
	data, err := fields.Fields("data")
	if err != nil {
		return rates{}, err
	}
	var found rates
	if found.put, err = data.Number("b_rate"); err != nil {
		return rates{}, err
	}
	found.owed, err = data.Number("d_rate")
	return found, err
}
