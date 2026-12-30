package reader

import (
	"context"
	"fmt"
	"math/big"

	"github.com/countheld/checker/internal/chain"
	"github.com/countheld/checker/internal/report"
)

// byHand says how to read the part of a claim that the vault's operator can set.
type byHand struct {
	reads  []chain.Read // run at the same moment as the claim
	amount func() *big.Int
	// when fills in when the number was last set, looking no further than the ledger the amounts are from. It is nil
	// when the vault runs code we have not read.
	when func(ctx context.Context, upTo uint32, asset report.Token, into *report.ByHand) error
}

// upshiftCode are the versions of Upshift's code, by hash, that announce every time the operator sets the amount
// counted as sent out. Moving money out or back changes it too, but is not announced as a setting.
var upshiftCode = map[string]bool{
	"4b3d9f6b09f7127b0ce81b0ce9d8428f3f960e4e3ce13c11c1cbb446cccc9e73": true,
	"3bd05dfa2bf65299d359e86a4672a45900e8c5768d9f056ad8da5ccd779bcd12": true,
}

const upshiftSetting = "deployed_assets_changed"

// upshiftByHand reads the amount an Upshift vault counts as sent out, which its operator can set.
func upshiftByHand(ctx context.Context, c *chain.Client, vault string) (*byHand, error) {
	var code map[string]string
	if err := c.All(ctx, c.Code(&code, vault)); err != nil {
		return nil, err
	}
	var number *big.Int
	h := &byHand{
		reads:  []chain.Read{c.Number(&number, vault, "get_deployed_assets")},
		amount: func() *big.Int { return number },
	}
	if !upshiftCode[code[vault]] {
		return h, nil
	}
	h.when = func(ctx context.Context, upTo uint32, asset report.Token, into *report.ByHand) error {
		last, since, err := c.LastEvent(ctx, vault, upshiftSetting, upTo)
		if err != nil {
			return fmt.Errorf("when the operator last set the amount: %w", err)
		}
		if last == nil {
			into.NotSetSince = &since
			return nil
		}
		change, err := settingChange(last)
		if err != nil {
			return fmt.Errorf("when the operator last set the amount: %w", err)
		}
		into.LastSet = &report.Setting{At: last.At, Change: asset.Of(change)}
		return nil
	}
	return h, nil
}

// settingChange is how far one setting moved the amount.
func settingChange(e *chain.Event) (*big.Int, error) {
	fields, err := chain.Fields(e.Value)
	if err != nil {
		return nil, err
	}
	before, err := fields.Number("old_amount")
	if err != nil {
		return nil, err
	}
	after, err := fields.Number("new_amount")
	if err != nil {
		return nil, err
	}
	return new(big.Int).Sub(after, before), nil
}

// untangledByHand is for a vault whose whole total is one number the contract keeps. It announces nothing when the
// number is set, so what can be said is that nothing has changed it since the contract was last written.
func untangledByHand(c *chain.Client, vault string, claimed func() *big.Int) *byHand {
	var written uint32
	return &byHand{
		reads:  []chain.Read{c.Written(&written, vault)},
		amount: claimed,
		when: func(ctx context.Context, _ uint32, _ report.Token, into *report.ByHand) error {
			since, err := c.ClosedBy(ctx, written)
			if err != nil {
				return fmt.Errorf("when the total was last set: %w", err)
			}
			into.NotSetSince = &since
			return nil
		},
	}
}
