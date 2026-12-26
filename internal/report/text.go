package report

import (
	"fmt"
	"io"
)

// Write prints the report for people.
func (r Report) Write(w io.Writer) error {
	p := &printer{w: w}
	p.line("%s, by %s", r.Name, r.Manager)
	p.row("Claimed", "%18s %s", r.Claimed.Short(), r.Asset.Symbol)
	p.row("In the contract", "%18s", r.InContract.Short())
	p.row("In linked wallets", "%18s", r.InWallets.Short())
	p.row("In other contracts", "%18s", r.InOthers.Short())
	p.row("Not shown", "%18s%s", r.NotShown.Short(), r.atMost())
	for _, h := range r.AlsoSeen {
		p.row("  also seen", "%18s %s, no price", h.Amount.Short(), h.Token.Symbol)
	}
	if l := r.Loans; l != nil {
		p.row("Loans", "%d pools still owed %s", l.Owing, l.Owed.Short())
		p.row("  past end date", "%d pools, %s", l.PastEnd, l.PastEndOwed.Short())
		p.row("  repaid so far", "%s", l.Repaid.Short())
	}
	p.row("Ledger", "%d, %s", r.Ledger, r.Time.Format("2 Jan 2006 15:04 UTC"))
	return p.err
}

// atMost says that the tokens we saw but did not price would bring the number down.
func (r Report) atMost() string {
	if len(r.AlsoSeen) == 0 || r.NotShown.Zero() {
		return ""
	}
	return " at most, before the tokens below"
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
