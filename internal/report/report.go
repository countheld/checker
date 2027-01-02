// Package report holds what the checker found out about a vault, and how it is shown.
package report

import (
	"math/big"
	"strings"
	"time"
)

// Token is a token as its own contract describes it.
type Token struct {
	Contract string `json:"contract"`
	Symbol   string `json:"symbol"` // any token can give itself any symbol
	Decimals int    `json:"decimals"`
	// StellarAsset says which Stellar asset the token is, as "code:issuer", or "native" for Stellar's own coin. It is
	// empty for a token that runs code of its own, and only looked up for the token a vault takes in.
	StellarAsset string `json:"stellar_asset,omitempty"`
}

// Is writes which token this is, so that two tokens with one symbol cannot be taken for each other.
func (t Token) Is() string {
	if t.StellarAsset == "native" {
		return t.Symbol + ", Stellar's own coin"
	}
	if _, issuer, ok := strings.Cut(t.StellarAsset, ":"); ok {
		return t.Symbol + ", issued by " + issuer
	}
	return t.Symbol + ", a token with its own code at " + t.Contract
}

// Amount is a number of tokens.
type Amount struct {
	Units    *big.Int // in the token's smallest unit
	Decimals int
}

// Of returns units of the token as an amount.
func (t Token) Of(units *big.Int) Amount { return Amount{Units: units, Decimals: t.Decimals} }

// Zero says whether there is nothing.
func (a Amount) Zero() bool { return a.Units.Sign() == 0 }

// String writes the exact amount, such as "1234.5".
func (a Amount) String() string {
	whole, rest := a.split()
	if rest = strings.TrimRight(rest, "0"); rest != "" {
		return whole + "." + rest
	}
	return whole
}

// MarshalText makes amounts exact text in JSON, because JSON numbers lose digits.
func (a Amount) MarshalText() ([]byte, error) { return []byte(a.String()), nil }

// Short writes the amount for people, such as "1,234.50". It cuts extra decimals and never rounds up.
func (a Amount) Short() string {
	whole, rest := a.split()
	sign := ""
	if strings.HasPrefix(whole, "-") {
		sign, whole = "-", whole[1:]
	}
	for i := len(whole) - 3; i > 0; i -= 3 {
		whole = whole[:i] + "," + whole[i:]
	}
	return sign + whole + "." + (rest + "00")[:2]
}

// split returns the digits before and after the decimal point.
func (a Amount) split() (whole, rest string) {
	digits := new(big.Int).Abs(a.Units).String()
	if missing := a.Decimals + 1 - len(digits); missing > 0 {
		digits = strings.Repeat("0", missing) + digits
	}
	whole, rest = digits[:len(digits)-a.Decimals], digits[len(digits)-a.Decimals:]
	if a.Units.Sign() < 0 {
		whole = "-" + whole
	}
	return whole, rest
}

// Holding is an amount of another token that belongs to a linked wallet: held by it, or owed by it.
type Holding struct {
	Token  Token  `json:"token"`
	Wallet string `json:"wallet"`
	Amount Amount `json:"amount"`
	Price  *Price `json:"price,omitempty"` // left out when no fresh price is published
}

// Price is a published price of one token, and what a holding comes to at it.
type Price struct {
	USD   Amount    `json:"usd"`
	At    time.Time `json:"at"`    // when it was published
	Worth Amount    `json:"worth"` // in the vault's own asset
}

// Place is money that another contract holds for the vault or its linked wallets, by that contract's own books.
type Place struct {
	Contract string `json:"contract"`
	Amount   Amount `json:"amount"`
}

// Loans is what a product that lends through pools says about its loans.
type Loans struct {
	Owing       int    `json:"pools_owing"`    // pools with a loan not fully repaid
	Owed        Amount `json:"owed"`           // what those pools are still owed, without interest
	PastEnd     int    `json:"pools_past_end"` // of those, pools past their end date
	PastEndOwed Amount `json:"past_end_owed"`
	Repaid      Amount `json:"repaid"`
}

// ByHand is the part of the claim that is a number the vault's operator can set, rather than one a contract works out.
// At most one of LastSet and NotSetSince is given. Neither is, when the vault runs code we have not read.
type ByHand struct {
	Amount      Amount     `json:"amount"`
	LastSet     *Setting   `json:"last_set,omitempty"`
	NotSetSince *time.Time `json:"not_set_since,omitempty"`
}

// Setting is a time the operator set that number.
type Setting struct {
	At     time.Time `json:"at"`
	Change Amount    `json:"change"` // how far it moved, below zero when it went down
}

// Arrival is a token that moved to a wallet, or was made for it.
type Arrival struct {
	Token  string `json:"token"` // its contract
	Wallet string `json:"wallet"`
}

// Report is what the checker found out about one vault. Every amount was true at the same moment.
type Report struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Manager  string    `json:"manager"`
	Contract string    `json:"contract"`
	Ledger   uint32    `json:"ledger"`
	Time     time.Time `json:"time"` // when the check was made, by the network's clock
	Asset    Token     `json:"asset"`
	Code     string    `json:"code"` // hash of the code the vault ran then
	// CodeChanged says that is not the code its registry entry was written against, so what the entry says about the
	// vault may no longer be true.
	CodeChanged bool `json:"code_changed"`
	// Archived says the vault's storage rent ran out and the network put its contract away. Using it restores it, so
	// nothing has used it since.
	Archived bool `json:"archived"`

	Claimed    Amount `json:"claimed"`
	InContract Amount `json:"in_contract"`
	InWallets  Amount `json:"in_wallets"` // the vault's own asset, in wallets its contract names
	InOthers   Amount `json:"in_others"`  // what other contracts, listed in Places, hold for it
	Borrowed   Amount `json:"borrowed"`   // of the vault's own asset, by linked wallets; it is taken off what is seen
	NotShown   Amount `json:"not_shown"`  // set by Finish

	Wallets []string `json:"wallets"`
	Places  []Place  `json:"places"`
	// NotFollowed is what the vault says is with contracts whose own books the checker cannot read. It was not looked
	// for, so it is neither confirmed nor ruled out. It is part of NotShown.
	NotFollowed []Place   `json:"not_followed"`
	AlsoSeen    []Holding `json:"also_seen"` // other tokens in those wallets, counted in no amount above
	AlsoOwed    []Holding `json:"also_owed"` // other tokens those wallets have borrowed, counted in none either
	// OtherWorth is what the priced ones come to in the vault's own asset, less the borrowed ones. It is left out
	// when nothing is priced, or something borrowed is not. It is no part of what was seen.
	OtherWorth *Amount `json:"other_worth,omitempty"`
	PriceError string  `json:"price_error,omitempty"` // why the prices could not be read
	// Unlisted are tokens that arrived in those wallets lately and that nothing names, so someone should look.
	Unlisted []Arrival `json:"unlisted"`
	Loans    *Loans    `json:"loans,omitempty"`
	ByHand   *ByHand   `json:"by_hand,omitempty"`

	// Powers are what can be done to the money without asking depositors, and who can. It is empty when the vault
	// runs code whose powers we have not read.
	Powers []Power `json:"powers"`
	// PowersCover says what Powers leaves out, when the money is partly with other contracts.
	PowersCover string `json:"powers_cover,omitempty"`
	// Stopped says the vault is paused now, so withdrawals fail.
	Stopped bool `json:"withdrawals_stopped"`
}

// Finish adds up the places and works out what is not shown: the claim, less everything seen in the vault's own asset,
// plus what linked wallets have borrowed of it, because borrowed money is owed back. It is never below zero, because a
// wallet may hold more than this vault's money, and never above the claim.
func (r *Report) Finish() {
	others := new(big.Int)
	for _, place := range r.Places {
		others.Add(others, place.Amount.Units)
	}
	r.InOthers = r.Asset.Of(others)
	left := new(big.Int).Sub(r.Claimed.Units, r.InContract.Units)
	left.Sub(left, r.InWallets.Units)
	left.Sub(left, r.InOthers.Units)
	left.Add(left, r.Borrowed.Units)
	if left.Sign() < 0 {
		left.SetInt64(0)
	}
	if left.Cmp(r.Claimed.Units) > 0 {
		left.Set(r.Claimed.Units)
	}
	r.NotShown = r.Asset.Of(left)
}
