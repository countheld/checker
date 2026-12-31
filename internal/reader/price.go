package reader

import (
	"context"
	"fmt"
	"math/big"
	"time"

	"github.com/stellar/go-stellar-sdk/xdr"

	"github.com/countheld/checker/internal/chain"
	"github.com/countheld/checker/internal/report"
)

// priceFeed is RedStone's price contract on Stellar mainnet. RedStone's own code and Stellar's documentation name it.
const priceFeed = "CBMGLKUQZVSAIL5CPDDAWSUY7MAKXISHMOZEVLMBUWBMFGHRJSR4WYRF"

// staleAfter is how old a price may be. The feed writes each at least every 12 hours.
const staleAfter = 24 * time.Hour

// quote is one token's price in dollars, as the feed last published it.
type quote struct {
	price *big.Int
	at    time.Time
}

// value says what the other tokens in the linked wallets are worth in the vault's own asset, where a price is
// published. It changes no amount: these are others' figures for what a token is worth, not money that was seen.
func value(ctx context.Context, c *chain.Client, r *report.Report) error {
	if len(r.AlsoSeen) == 0 {
		return nil
	}
	quotes := map[string]*quote{}
	tokens := []string{r.Asset.Contract}
	for _, holdings := range [][]report.Holding{r.AlsoSeen, r.AlsoOwed} {
		for _, h := range holdings {
			tokens = append(tokens, h.Token.Contract)
		}
	}
	var decimals *big.Int
	reads := []chain.Read{c.Number(&decimals, priceFeed, "decimals")}
	found := make([]*quote, len(tokens))
	for i, token := range tokens {
		asked, err := chain.AddressValue(token)
		if err != nil {
			return err
		}
		reads = append(reads, chain.Answer(c, &found[i], toQuote, priceFeed, "lastprice", stellarAsset(asked)))
	}
	if err := c.All(ctx, reads...); err != nil {
		return fmt.Errorf("the prices: %w", err)
	}
	if !decimals.IsInt64() || decimals.Int64() > maxDecimals {
		return fmt.Errorf("the prices: %s decimals", decimals)
	}
	for i, q := range found {
		if q != nil && r.Time.Sub(q.at) <= staleAfter {
			quotes[tokens[i]] = q
		}
	}
	setWorth(r, quotes, int(decimals.Int64()))
	return nil
}

// setWorth puts a value on each holding that has a price, and adds them up, less what was borrowed. There is no total
// when something borrowed has no price, because the total would be too high.
func setWorth(r *report.Report, quotes map[string]*quote, decimals int) {
	base := quotes[r.Asset.Contract]
	if base == nil {
		return
	}
	worth := func(h *report.Holding, owed bool) *big.Int {
		q := quotes[h.Token.Contract]
		if q == nil || h.Token.Contract == r.Contract { // the vault's own shares are worth what we are checking
			return nil
		}
		units := new(big.Int).Mul(h.Amount.Units, q.price)
		units.Mul(units, tenTo(r.Asset.Decimals))
		per := new(big.Int).Mul(base.price, tenTo(h.Token.Decimals))
		if owed { // what is owed is rounded up, what is held down
			units.Add(units, new(big.Int).Sub(per, big.NewInt(1)))
		}
		units.Quo(units, per)
		h.Price = &report.Price{USD: report.Amount{Units: q.price, Decimals: decimals}, At: q.at, Worth: r.Asset.Of(units)}
		return units
	}
	total, priced, unknownDebt := new(big.Int), false, false
	for i := range r.AlsoSeen {
		if units := worth(&r.AlsoSeen[i], false); units != nil {
			total.Add(total, units)
			priced = true
		}
	}
	for i := range r.AlsoOwed {
		if units := worth(&r.AlsoOwed[i], true); units != nil {
			total.Sub(total, units)
		} else {
			unknownDebt = true
		}
	}
	if !priced || unknownDebt {
		return
	}
	if total.Sign() < 0 {
		total.SetInt64(0)
	}
	sum := r.Asset.Of(total)
	r.OtherWorth = &sum
}

func tenTo(n int) *big.Int { return new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(n)), nil) }

// stellarAsset is how the feed is asked for a token that lives on Stellar.
func stellarAsset(token xdr.ScVal) xdr.ScVal {
	name := xdr.ScSymbol("Stellar")
	choice := &xdr.ScVec{{Type: xdr.ScValTypeScvSymbol, Sym: &name}, token}
	return xdr.ScVal{Type: xdr.ScValTypeScvVec, Vec: &choice}
}

// toQuote decodes what the feed answers: nothing for a token it has no price for, or the price and its time.
func toQuote(v xdr.ScVal) (*quote, error) {
	if v.Type == xdr.ScValTypeScvVoid {
		return nil, nil
	}
	fields, err := chain.Fields(v)
	if err != nil {
		return nil, err
	}
	price, err := fields.Number("price")
	if err != nil {
		return nil, err
	}
	if price.Sign() <= 0 {
		return nil, fmt.Errorf("a price of %s", price)
	}
	at, err := fields.Time("timestamp")
	if err != nil {
		return nil, err
	}
	return &quote{price: price, at: at}, nil
}
