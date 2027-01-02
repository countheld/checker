package report

import (
	"fmt"
	"io"
	"strings"
	"time"
)

// Write prints the report for people.
func (r Report) Write(w io.Writer) error {
	p := &printer{w: w}
	p.line("%s, by %s", r.Name, r.Manager)
	if r.CodeChanged {
		p.line("  The vault's code has changed since its registry entry was written.")
	}
	if r.Archived {
		p.line("  The network has archived the vault's contract: its storage rent ran out, and nothing has used it since.")
	}
	p.row("Token", "%s", r.Asset.Is())
	p.row("Claimed", "%18s %s", r.Claimed.Short(), r.Asset.Symbol)
	p.row("In the contract", "%18s", r.InContract.Short())
	p.row("In linked wallets", "%18s", r.InWallets.Short())
	p.row("In other contracts", "%18s", r.InOthers.Short())
	if !r.Borrowed.Zero() {
		p.row("Borrowed", "%18s by linked wallets, taken off", r.Borrowed.Short())
	}
	p.row("Not shown", "%18s%s", r.NotShown.Short(), r.bound())
	for _, n := range r.NotFollowed {
		p.row("  not checked", "%18s the vault says is with %s, whose books we cannot read", n.Amount.Short(), n.Contract)
	}
	for _, h := range r.AlsoSeen {
		p.row("  also seen", "%18s %s, %s", h.Amount.Short(), h.Token.Symbol, r.priceOf(h))
	}
	for _, h := range r.AlsoOwed {
		p.row("  also borrowed", "%18s %s, %s", h.Amount.Short(), h.Token.Symbol, r.priceOf(h))
	}
	if r.OtherWorth != nil {
		p.row("  priced ones", "%18s %s at published prices, not counted above", r.OtherWorth.Short(), r.Asset.Symbol)
	}
	if r.PriceError != "" {
		p.row("  no prices", "%s", r.PriceError)
	}
	for _, a := range r.Unlisted {
		p.row("  new, not listed", "%s arrived at %s", a.Token, a.Wallet)
	}
	if h := r.ByHand; h != nil {
		p.row("Operator can set", "%18s", h.Amount.Short())
		switch {
		case h.LastSet != nil:
			p.row("  last set", "%s, %s", day(h.LastSet.At), moved(h.LastSet.Change))
		case h.NotSetSince != nil:
			p.row("  not set since", "%s", day(*h.NotSetSince))
		default:
			p.row("  last set", "not known: the contract runs code we have not read")
		}
	}
	if l := r.Loans; l != nil {
		p.row("Loans", "%d pools still owed %s", l.Owing, l.Owed.Short())
		p.row("  past end date", "%d pools, %s", l.PastEnd, l.PastEndOwed.Short())
		p.row("  repaid so far", "%s", l.Repaid.Short())
	}
	p.powers(r)
	p.row("Ledger", "%d, %s", r.Ledger, r.Time.Format("2 Jan 2006 15:04 UTC"))
	return p.err
}

// canWords are the powers in plain words.
var canWords = map[string]string{
	StopWithdrawals:   "Stop withdrawals",
	SendOut:           "Send money out",
	SetTotal:          "Set the total",
	ReplaceCode:       "Replace the code",
	MoveStrategies:    "Move money",
	ChooseTotalSetter: "Pick who sets it",
	ChoosePools:       "Pick the pools",
	ChangeFee:         "Change the fee",
}

// powers writes who can do what to the money.
func (p *printer) powers(r Report) {
	if r.Stopped {
		p.line("  Withdrawals are stopped: the vault is paused.")
	}
	if len(r.Powers) == 0 {
		p.row("Who can change it", "not known: the contract runs code whose powers we have not read")
		return
	}
	p.line("  Without asking depositors:")
	for _, power := range r.Powers {
		if s := power.By; s == nil {
			nobody := "nobody"
			if power.Source != "" {
				nobody += ", going by what is published, not read from the chain"
			}
			p.row("  "+canWords[power.Can], "%s", nobody)
		} else {
			through := ""
			if s.Through != "" {
				through = ", through contract " + s.Through
			}
			p.row("  "+canWords[power.Can], "%s: %s%s", s.Count(), s.Address, through)
		}
		if power.Approved != nil {
			p.row("    approved now", "%s %s", power.Approved.Short(), r.Asset.Symbol)
		}
		if power.Note != "" {
			p.line("      %s", power.Note)
		}
	}
	if r.PowersCover != "" {
		p.line("      %s", r.PowersCover)
	}
}

// priceOf says what a holding is worth, if a price is published.
func (r Report) priceOf(h Holding) string {
	if h.Price == nil {
		return "no price"
	}
	return fmt.Sprintf("worth %s %s at $%s", h.Price.Worth.Short(), r.Asset.Symbol, h.Price.USD)
}

// day writes a date.
func day(t time.Time) string { return t.Format("2 Jan 2006") }

// moved writes how far a setting moved a number.
func moved(change Amount) string {
	switch change.Units.Sign() {
	case 1:
		return "up " + change.Short()
	case -1:
		return "down " + strings.TrimPrefix(change.Short(), "-")
	}
	return "to the same number"
}

// bound says which way the tokens not counted would move the number: what was seen would bring it down, and what
// was borrowed would push it up.
func (r Report) bound() string {
	seen, owed := len(r.AlsoSeen) > 0, len(r.AlsoOwed) > 0
	switch {
	case seen && owed:
		return ", before the other tokens and loans below"
	case seen && !r.NotShown.Zero():
		return " at most, before the tokens below"
	case owed:
		return " at least, before the loans below"
	}
	return ""
}

// printer remembers the first error, so each line does not have to check.
type printer struct {
	w   io.Writer
	err error
}

func (p *printer) line(format string, args ...any) {
	if p.err == nil {
		_, p.err = fmt.Fprintf(p.w, format+"\n", args...)
	}
}

func (p *printer) row(label, format string, args ...any) {
	p.line("  %-18s %s", label, fmt.Sprintf(format, args...))
}
