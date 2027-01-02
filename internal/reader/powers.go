package reader

import (
	"context"
	"fmt"
	"math/big"
	"strings"

	"github.com/stellar/go-stellar-sdk/strkey"

	"github.com/countheld/checker/internal/chain"
	"github.com/countheld/checker/internal/report"
)

// powers says how to find out who can do what to a vault's money. What each function does was read from one version
// of the code, so nothing is said about any other.
type powers struct {
	read map[string]bool // the versions of the code this was read from, by hash
	list func(ctx context.Context, r *report.Report) error
}

// signer says whose signature the network asks for when a contract wants address to agree.
func signer(ctx context.Context, c *chain.Client, address string) (*report.Signer, error) {
	s := &report.Signer{Address: address}
	if !strkey.IsValidEd25519PublicKey(address) {
		return s, nil
	}
	var keys chain.Keys
	if err := c.All(ctx, c.Keys(&keys, address)); err != nil {
		return nil, err
	}
	s.Signatures, s.Keys = keys.Needed, keys.Held
	return s, nil
}

// holders says whose signature each address asks for that a contract keeps under the names.
func holders(ctx context.Context, c *chain.Client, contract string, names ...string) ([]*report.Signer, chain.Storage, error) {
	var kept map[string]chain.Storage
	if err := c.All(ctx, c.Storage(&kept, contract)); err != nil {
		return nil, nil, err
	}
	found := make([]*report.Signer, len(names))
	for i, name := range names {
		address, err := kept[contract].Address(name)
		if err != nil {
			return nil, nil, err
		}
		if found[i], err = signer(ctx, c, address); err != nil {
			return nil, nil, err
		}
	}
	return found, kept[contract], nil
}

// upshiftRead are the versions of Upshift's code whose powers were read. On 1 January 2027 the network, asked to
// simulate each call, wanted the signature of the admin or the operator as listed below.
var upshiftRead = map[string]bool{
	"4b3d9f6b09f7127b0ce81b0ce9d8428f3f960e4e3ce13c11c1cbb446cccc9e73": true,
	"3bd05dfa2bf65299d359e86a4672a45900e8c5768d9f056ad8da5ccd779bcd12": true,
}

func upshiftPowers(c *chain.Client, vault string) *powers {
	return &powers{read: upshiftRead, list: func(ctx context.Context, r *report.Report) error {
		by, _, err := holders(ctx, c, vault, "Admin", "Operator")
		if err != nil {
			return err
		}
		admin, operator := by[0], by[1]
		if err := c.All(ctx, chain.Answer(c, &r.Stopped, chain.Bool, vault, "is_paused")); err != nil {
			return err
		}
		r.Powers = []report.Power{
			{Can: report.StopWithdrawals, By: admin, Note: "Pausing the vault stops deposits and withdrawals."},
			{Can: report.SendOut, By: operator, Note: "Only to wallets and strategies the admin has listed. A withdrawal is paid only from the cash still in the contract."},
			{Can: report.SetTotal, By: operator, Note: "The operator sets the amount counted as sent out, within limits the admin sets."},
			{Can: report.ChangeFee, Note: "The contract has no fee setting."},
			{Can: report.ReplaceCode, By: admin, Note: "It takes effect at once."},
		}
		return nil
	}}
}

// defindexRead is the version of DeFindex's vault code whose powers were read.
var defindexRead = map[string]bool{"ae3409a4090bc087b86b4e9b444d2b8017ccd97b90b069d44d005ab9f8e1468b": true}

const (
	defindexRoles = "https://docs.defindex.io/integration-guide/vault-roles"
	defindexStore = "https://github.com/paltalabs/defindex/blob/a0fcabfae38f1c7b0c9c2f10ff51d225f8edc2f1/apps/contracts/vault/src/storage.rs"
	defindexFunds = "https://github.com/paltalabs/defindex/blob/a0fcabfae38f1c7b0c9c2f10ff51d225f8edc2f1/apps/contracts/vault/src/funds.rs"
	// sharedManager is the code of a contract that many vaults name as their manager. It acts for the account kept
	// for each vault as "admin", and it has no way to replace its own code.
	sharedManager = "c43732190e507b9a0c6a7a8ee644cfe159103fb2029b2d42b9457f85e580b3e9"
)

func defindexPowers(c *chain.Client, vault string, strategies []string) *powers {
	return &powers{read: defindexRead, list: func(ctx context.Context, r *report.Report) error {
		by, kept, err := holders(ctx, c, vault, "Manager", "RebalanceManager")
		if err != nil {
			return err
		}
		manager, rebalancer := by[0], by[1]
		var limits chain.Storage // what a manager contract we have read keeps for this vault
		if manager.Contract() {
			if manager, limits, err = behind(ctx, c, manager, vault); err != nil {
				return fmt.Errorf("who runs the manager contract: %w", err)
			}
		}
		fees, err := defindexFee(ctx, c, kept, manager, limits)
		if err != nil {
			return fmt.Errorf("who can change the fee: %w", err)
		}
		if r.PowersCover, err = defindexCover(ctx, c, strategies); err != nil {
			return fmt.Errorf("where the strategies put money: %w", err)
		}
		upgradable, err := kept.Bool("Upgradable")
		if err != nil {
			return err
		}
		replace := report.Power{Can: report.ReplaceCode, Note: "The vault was set up so that its code cannot be replaced."}
		if upgradable {
			replace = report.Power{Can: report.ReplaceCode, By: manager, Note: "It takes effect at once."}
		}
		r.Powers = []report.Power{
			{Can: report.StopWithdrawals, Note: "DeFindex says no role can take or hold back depositors' money.", Source: defindexRoles},
			{Can: report.SendOut, Note: "DeFindex says no role can take depositors' money.", Source: defindexRoles},
			{Can: report.SetTotal, Note: "The published code adds the total up.", Source: defindexFunds},
		}
		r.Powers = append(append(r.Powers, fees...),
			replace,
			report.Power{Can: report.MoveStrategies, By: rebalancer, Note: "Between the strategies the vault was set up with. The manager can too."},
		)
		return nil
	}}
}

// defindexFee says who can change the share of the earnings the vault keeps as its fee. The shared manager contract
// lets two accounts do it, between limits that the first of them sets.
func defindexFee(ctx context.Context, c *chain.Client, kept chain.Storage, manager *report.Signer, limits chain.Storage) ([]report.Power, error) {
	fee, err := kept.Number("VaultFee")
	if err != nil {
		return nil, err
	}
	share := "A share of what the vault earns, not of what was put in. Now " + percent(fee) + "; "
	if limits == nil {
		return []report.Power{{Can: report.ChangeFee, By: manager, Note: share + "the published code allows up to 90%.", Source: defindexStore}}, nil
	}
	low, err := limits.Number("min_fee_bps")
	if err != nil {
		return nil, err
	}
	high, err := limits.Number("max_fee_bps")
	if err != nil {
		return nil, err
	}
	keepers, _, err := holders(ctx, c, manager.Through, "FeeMgr")
	if err != nil {
		return nil, err
	}
	keepers[0].Through = manager.Through
	return []report.Power{
		{Can: report.ChangeFee, By: manager, Note: share + "the manager contract holds it between " + percent(low) + " and " + percent(high) + ", limits this account can change."},
		{Can: report.ChangeFee, By: keepers[0], Note: "The manager contract's fee keeper, within the same limits."},
	}, nil
}

// defindexCover says what a DeFindex vault's rows leave out. They are read from the vault, and its strategies are
// contracts of their own. A strategy whose settings name Upshift can move money under an Upshift vault's powers.
func defindexCover(ctx context.Context, c *chain.Client, strategies []string) (string, error) {
	if len(strategies) == 0 {
		return "", nil
	}
	var kept map[string]chain.Storage
	if err := c.All(ctx, c.Storage(&kept, strategies...)); err != nil {
		return "", err
	}
	cover := "These rows are about the vault contract. Money that is not in it is with strategy contracts, which have keys of their own that are not shown."
	for _, strategy := range strategies {
		if venue(kept[strategy]) == "Upshift" {
			return cover + " Some of them can put money into Upshift vaults. Money there is also under that vault's admin and operator, who can pause it, send it on and set part of its total.", nil
		}
	}
	return cover, nil
}

// venue is where a strategy's settings say it puts money, or nothing for a strategy that does not say.
func venue(kept chain.Storage) string {
	config, err := kept.Fields("Config")
	if err != nil {
		return ""
	}
	named, err := config.List("venue")
	if err != nil || len(named) == 0 {
		return ""
	}
	name, err := chain.Text(named[0])
	if err != nil {
		return ""
	}
	return name
}

// percent writes hundredths of a percent as a percentage, such as 150 as 1.5%.
func percent(hundredths *big.Int) string {
	whole := new(big.Rat).SetFrac(hundredths, big.NewInt(100)).FloatString(2)
	return strings.TrimSuffix(strings.TrimRight(whole, "0"), ".") + "%"
}

// behind follows a manager that is a contract to the account that signs through it, if we have read its code, and
// returns what that contract keeps for the vault.
func behind(ctx context.Context, c *chain.Client, manager *report.Signer, vault string) (*report.Signer, chain.Storage, error) {
	var code map[string]string
	if err := c.All(ctx, c.Code(&code, manager.Address)); err != nil {
		return nil, nil, err
	}
	if code[manager.Address] != sharedManager {
		return manager, nil, nil
	}
	who, err := chain.AddressValue(vault)
	if err != nil {
		return nil, nil, err
	}
	var config chain.Storage
	if err := c.All(ctx, chain.Answer(c, &config, chain.Fields, manager.Address, "get_vault_config", who)); err != nil {
		return nil, nil, err
	}
	address, err := config.Address("admin")
	if err != nil {
		return nil, nil, err
	}
	found, err := signer(ctx, c, address)
	if err != nil {
		return nil, nil, err
	}
	found.Through = manager.Address
	return found, config, nil
}

// untangledRead is the version of Untangled's vault code whose powers were read. It has no function that stops the
// vault and none that replaces its code.
var untangledRead = map[string]bool{"62e8089edc7842fffb1bf6394a40b25238f721ea1d4d113311984047acbd4ab1": true}

// untangledPowers needs how much the treasury has approved the vault to pay out, which approved reads.
func untangledPowers(c *chain.Client, vault string, approved func() *big.Int) *powers {
	return &powers{read: untangledRead, list: func(ctx context.Context, r *report.Report) error {
		by, _, err := holders(ctx, c, vault, "Treasury", "Oracle")
		if err != nil {
			return err
		}
		treasury, oracle := by[0], by[1]
		allowed := r.Asset.Of(approved())
		r.Powers = []report.Power{
			{Can: report.StopWithdrawals, By: treasury, Approved: &allowed, Note: "Withdrawals are paid from the treasury wallet, only as far as it has approved. It can approve more at any time."},
			{Can: report.SendOut, By: treasury, Note: "Every deposit goes straight on to the treasury wallet, which can send it elsewhere."},
			{Can: report.SetTotal, By: oracle, Note: "The total is one number that is typed in."},
			{Can: report.ChooseTotalSetter, By: treasury},
			{Can: report.ChangeFee, Note: "The contract has no fee setting."},
			{Can: report.ReplaceCode, Note: "The contract has no way to replace its own code."},
		}
		return nil
	}}
}

// defaRead is the version of DeFa's counting contract whose powers were read.
var defaRead = map[string]bool{"c52393a20f9409fb7e30e38c801b259a15cbc4f9f8229950cf2eb01505cb1203": true}

func defaPowers(c *chain.Client, counter string) *powers {
	return &powers{read: defaRead, list: func(ctx context.Context, r *report.Report) error {
		by, _, err := holders(ctx, c, counter, "Owner")
		if err != nil {
			return err
		}
		r.Powers = []report.Power{
			{Can: report.ChoosePools, By: by[0], Note: "Which loan pools the counting contract takes reports from."},
			{Can: report.ReplaceCode, By: by[0], Note: "It takes effect at once."},
		}
		r.PowersCover = "This is about the contract that counts. The money is lent through separate pool contracts, and who can do what with those is not shown."
		return nil
	}}
}
