// Package reader knows how each kind of vault keeps its numbers.
package reader

import (
	"context"
	"fmt"
	"maps"
	"math/big"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/stellar/go-stellar-sdk/strkey"

	"github.com/countheld/registry"

	"github.com/countheld/checker/internal/chain"
	"github.com/countheld/checker/internal/report"
)

// finder looks up what a kind of vault says about itself, before anything is counted.
type finder func(context.Context, *chain.Client, registry.Vault) (*found, error)

// found is where a vault's money can be, and how to read what the vault claims.
type found struct {
	asset   string // the token the vault takes in
	claim   chain.Read
	claimed *big.Int // set by claim
	holders []string // contracts that belong to the vault itself
	wallets []string // wallets the contract names
	places  []place  // other contracts that hold money for the vault
	// notFollowed is what the vault says is with contracts whose books cannot be read, by contract, once the claim is
	// read. It is nil for a kind of vault that says no such thing.
	notFollowed func() map[string]*big.Int
	reads       []chain.Read // anything else that has to be read at the same moment as the claim
	loans       func(now time.Time, asset report.Token) (*report.Loans, error)
	byHand      *byHand // nil when nobody sets a part of the claim
	powers      *powers
}

// place is another contract that says, in its own books, what it holds for the vault.
type place struct {
	contract string
	reads    []chain.Read
	held     func() (*big.Int, error) // works out the amount once the reads and the claim are done
}

// maxDecimals is more than any real token has. An amount on Stellar has at most 39 digits.
const maxDecimals = 38

// maxSymbol is longer than any real token's name for itself. A Stellar asset's has at most 12 characters.
const maxSymbol = 32

var finders = map[string]finder{
	"upshift":   findUpshift,
	"untangled": findUntangled,
	"defa":      findDefa,
	"defindex":  findDefindex,
}

// Read checks one vault. It gives a full report or an error, never half a report.
func Read(ctx context.Context, c *chain.Client, v registry.Vault) (report.Report, error) {
	find, ok := finders[v.Reader]
	if !ok {
		return report.Report{}, fmt.Errorf("no reader called %q", v.Reader)
	}
	at, err := find(ctx, c, v)
	if err != nil {
		return report.Report{}, err
	}
	at.wallets = accounts(at.wallets)
	r := report.Report{
		ID: v.ID, Name: v.Name, Manager: v.Manager, Contract: v.Contract,
		Wallets: at.wallets, Places: []report.Place{}, NotFollowed: []report.Place{}, AlsoSeen: []report.Holding{}, AlsoOwed: []report.Holding{},
		Unlisted: []report.Arrival{}, Powers: []report.Power{},
	}
	// The entry may name the vault's own token too. Those balances are already counted.
	tokens := slices.DeleteFunc(slices.Clone(v.WalletTokens), func(token string) bool { return token == at.asset })
	others := make([]report.Token, len(tokens))
	reads := describe(c, at.asset, &r.Asset)
	for i, token := range tokens {
		reads = append(reads, describe(c, token, &others[i])...)
	}
	if err := c.All(ctx, reads...); err != nil {
		return report.Report{}, err
	}
	if r.Asset.StellarAsset, err = c.StellarAsset(ctx, at.asset); err != nil {
		return report.Report{}, err
	}
	kept, err := findBooks(ctx, c, at.wallets)
	if err != nil {
		return report.Report{}, err
	}
	if err := count(ctx, c, at, others, kept, &r); err != nil {
		return report.Report{}, err
	}
	if r.Time, err = c.ClosedBy(ctx, r.Ledger); err != nil {
		return report.Report{}, err
	}
	if at.byHand != nil && at.byHand.when != nil {
		if err := at.byHand.when(ctx, r.Ledger, r.Asset, r.ByHand); err != nil {
			return report.Report{}, err
		}
	}
	if at.loans != nil {
		if r.Loans, err = at.loans(r.Time, r.Asset); err != nil {
			return report.Report{}, err
		}
	}
	// Who can do what is not an amount, so it need not be of the same moment.
	if at.powers != nil && at.powers.read[r.Code] {
		if err := at.powers.list(ctx, &r); err != nil {
			return report.Report{}, fmt.Errorf("who can do what: %w", err)
		}
	}
	// Prices are others' figures and no part of what was seen, so not getting them does not fail the report.
	if err := value(ctx, c, &r); err != nil {
		r.PriceError = err.Error()
	}
	// This is no amount, only something for someone to look at, so it need not be of the same moment.
	if r.Unlisted, err = unlisted(ctx, c, v, at.asset, at.wallets, r.Ledger); err != nil {
		return report.Report{}, err
	}
	r.CodeChanged = r.Code != v.Code
	if err := notBelowZero(r); err != nil {
		return report.Report{}, err
	}
	r.Finish()
	return r, nil
}

// count fills in the amounts, all true at the same moment.
func count(ctx context.Context, c *chain.Client, at *found, others []report.Token, kept *books, r *report.Report) error {
	inContract := make([]*big.Int, len(at.holders))
	inWallets := make([]*big.Int, len(at.wallets))
	seen := make([]*big.Int, len(at.wallets)*len(others))

	var vault chain.Running
	var steady []chain.Read
	reads := []chain.Read{at.claim, c.Running(&vault, r.Contract)}
	for i, holder := range at.holders {
		reads = append(reads, c.Balance(&inContract[i], at.asset, holder))
	}
	for i, wallet := range at.wallets {
		reads = append(reads, c.Balance(&inWallets[i], at.asset, wallet))
		for j, token := range others {
			// The other tokens a wallet holds seldom move, and there can be many of them.
			steady = append(steady, c.Balance(&seen[i*len(others)+j], token.Contract, wallet))
		}
	}
	for _, p := range at.places {
		reads = append(reads, p.reads...)
	}
	moving, held := kept.reads(c)
	reads, steady = append(reads, moving...), append(steady, held...)
	reads = append(reads, at.reads...)
	if at.byHand != nil {
		reads = append(reads, at.byHand.reads...)
	}
	ledger, err := c.OneMoment(ctx, reads, steady)
	if err != nil {
		return err
	}
	r.Ledger, r.Code, r.Archived = ledger, vault.Code, vault.Archived
	r.Claimed = r.Asset.Of(at.claimed)
	r.InContract = r.Asset.Of(sum(inContract))
	r.InWallets = r.Asset.Of(sum(inWallets))
	if at.byHand != nil {
		r.ByHand = &report.ByHand{Amount: r.Asset.Of(at.byHand.amount())}
	}
	borrowed, alsoOwed, err := kept.owed(r.Asset.Contract)
	if err != nil {
		return err
	}
	r.Borrowed, r.AlsoOwed = r.Asset.Of(borrowed), alsoOwed
	for _, p := range at.places {
		held, err := p.held()
		if err != nil {
			return fmt.Errorf("what %s holds: %w", p.contract, err)
		}
		r.Places = append(r.Places, report.Place{Contract: p.contract, Amount: r.Asset.Of(held)})
	}
	if at.notFollowed != nil {
		said := at.notFollowed()
		for _, contract := range slices.Sorted(maps.Keys(said)) {
			if said[contract].Sign() != 0 {
				r.NotFollowed = append(r.NotFollowed, report.Place{Contract: contract, Amount: r.Asset.Of(said[contract])})
			}
		}
	}
	for i, wallet := range at.wallets {
		for j, token := range others {
			if amount := token.Of(seen[i*len(others)+j]); !amount.Zero() {
				r.AlsoSeen = append(r.AlsoSeen, report.Holding{Token: token, Wallet: wallet, Amount: amount})
			}
		}
	}
	deposits, alsoSeen, err := kept.put(r.Asset.Contract, r.AlsoSeen)
	if err != nil {
		return err
	}
	r.AlsoSeen = alsoSeen
	for _, d := range deposits {
		r.Places = append(r.Places, report.Place{Contract: d.pool, Amount: r.Asset.Of(d.amount)})
	}
	return nil
}

// describe asks a token's contract for its name and how many decimals it has.
func describe(c *chain.Client, contract string, into *report.Token) []chain.Read {
	into.Contract = contract
	return []chain.Read{
		func(ctx context.Context) (chain.Seen, error) {
			seen, err := c.Text(&into.Symbol, contract, "symbol")(ctx)
			if into.Symbol == "native" { // what the network calls its own coin
				into.Symbol = "XLM"
			}
			if err == nil && !plain(into.Symbol) {
				return seen, fmt.Errorf("token %s calls itself %q, which is not a name to print", contract, into.Symbol)
			}
			return seen, err
		},
		func(ctx context.Context) (chain.Seen, error) {
			var decimals *big.Int
			seen, err := c.Number(&decimals, contract, "decimals")(ctx)
			if err != nil {
				return seen, err
			}
			if !decimals.IsInt64() || decimals.Int64() < 0 || decimals.Int64() > maxDecimals {
				return seen, fmt.Errorf("token %s says it has %s decimals", contract, decimals)
			}
			into.Decimals = int(decimals.Int64())
			return seen, nil
		},
	}
}

// plain says whether a token's name for itself can be printed. It is whatever the token's own code says, so it could
// hold a new line, or characters that change how the text around it is read.
func plain(symbol string) bool {
	unprintable := func(r rune) bool { return !unicode.IsPrint(r) }
	return symbol != "" && len(symbol) <= maxSymbol && strings.IndexFunc(symbol, unprintable) < 0
}

func sum(amounts []*big.Int) *big.Int {
	total := new(big.Int)
	for _, amount := range amounts {
		total.Add(total, amount)
	}
	return total
}

// accounts keeps the addresses that are accounts, which are what a wallet is here. A vault can name a contract instead,
// and a contract such as a lending pool holds other people's money, so its balance says nothing about the vault.
func accounts(addresses []string) []string {
	return slices.DeleteFunc(addresses, func(a string) bool { return !strkey.IsValidEd25519PublicKey(a) })
}

// notBelowZero refuses a report with an amount no vault can have. Balances are checked as they are read.
func notBelowZero(r report.Report) error {
	amounts := []report.Amount{r.Claimed}
	if r.ByHand != nil {
		amounts = append(amounts, r.ByHand.Amount)
	}
	for _, place := range slices.Concat(r.Places, r.NotFollowed) {
		amounts = append(amounts, place.Amount)
	}
	for _, amount := range amounts {
		if amount.Units.Sign() < 0 {
			return fmt.Errorf("an amount of %s %s is below zero", amount, r.Asset.Symbol)
		}
	}
	return nil
}

// unique drops repeats and anything already in skip, so no wallet is counted twice.
func unique(addresses []string, skip ...string) []string {
	had := map[string]bool{}
	for _, address := range skip {
		had[address] = true
	}
	kept := []string{}
	for _, address := range addresses {
		if !had[address] {
			had[address] = true
			kept = append(kept, address)
		}
	}
	return kept
}
