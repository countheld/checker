package reader

import (
	"encoding/hex"
	"math/big"
	"strings"
	"testing"

	"github.com/stellar/go-stellar-sdk/xdr"

	"github.com/countheld/checker/internal/chain"
	"github.com/countheld/checker/internal/fakerpc"
	"github.com/countheld/checker/internal/report"
)

var (
	admin    = fakerpc.Account(20)
	operator = fakerpc.Account(21)
	managing = fakerpc.Contract(22)
)

func hash(t *testing.T, s string) (h xdr.Hash) {
	t.Helper()
	raw, err := hex.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return xdr.Hash(raw)
}

func kept(pairs ...any) *xdr.ScMap {
	var items []xdr.ScVal
	for i := 0; i < len(pairs); i += 2 {
		items = append(items, fakerpc.List(fakerpc.Symbol(pairs[i].(string))), pairs[i+1].(xdr.ScVal))
	}
	return fakerpc.Pairs(items...)
}

// ask runs one kind of vault's list of powers against the fake chain.
func ask(t *testing.T, s *fakerpc.Server, p func(*chain.Client) *powers) (report.Report, error) {
	t.Helper()
	c := chain.New(s.URL, 0)
	defer c.Close()
	r := report.Report{Asset: report.Token{Symbol: "USDC", Decimals: 2}}
	err := p(c).list(t.Context(), &r)
	return r, err
}

// who writes a report's powers as "what: how many of how many, by whom", to compare in one look.
func who(r report.Report) []string {
	var lines []string
	for _, p := range r.Powers {
		line := p.Can + " nobody"
		if s := p.By; s != nil {
			name := map[string]string{admin: "admin", operator: "operator", managing: "contract"}[s.Address]
			line = p.Can + " " + name + " " + big.NewInt(int64(s.Signatures)).String() + "/" + big.NewInt(int64(s.Keys)).String()
			if s.Through != "" {
				line += " through"
			}
		}
		lines = append(lines, line)
	}
	return lines
}

func says(t *testing.T, r report.Report, want ...string) {
	t.Helper()
	if got := strings.Join(who(r), "; "); got != strings.Join(want, "; ") {
		t.Errorf("got  %s\nwant %s", got, strings.Join(want, "; "))
	}
}

func twoAccounts(t *testing.T) *fakerpc.Server {
	s := fakerpc.New(t)
	s.Accounts[admin] = fakerpc.Keys{Own: 1}
	s.Accounts[operator] = fakerpc.Keys{Own: 1, Needs: 2, Others: []int{1, 1}}
	return s
}

func TestUpshiftPowers(t *testing.T) {
	s := twoAccounts(t)
	s.Contracts[vault] = kept("Admin", fakerpc.Address(admin), "Operator", fakerpc.Address(operator))
	say(s, vault+" is_paused", fakerpc.Bool(true))
	r, err := ask(t, s, func(c *chain.Client) *powers { return upshiftPowers(c, vault) })
	if err != nil {
		t.Fatal(err)
	}
	says(t, r, "stop_withdrawals admin 1/1", "send_out operator 2/3", "set_total operator 2/3", "change_fee nobody", "replace_code admin 1/1")
	if !r.Stopped {
		t.Error("the vault is paused, and the report does not say so")
	}
}

func TestDefindexPowers(t *testing.T) {
	s := twoAccounts(t)
	vaultKeeps := func(upgradable bool) {
		s.Contracts[vault] = kept("Manager", fakerpc.Address(managing), "RebalanceManager", fakerpc.Address(operator), "Upgradable", fakerpc.Bool(upgradable), "VaultFee", fakerpc.U32(150))
	}
	vaultKeeps(true)
	s.Contracts[managing] = kept("FeeMgr", fakerpc.Address(operator))
	s.Code[managing] = hash(t, sharedManager)
	say(s, managing+" get_vault_config "+vault, fakerpc.Map(fakerpc.Symbol("admin"), fakerpc.Address(admin),
		fakerpc.Symbol("max_fee_bps"), fakerpc.U32(8000), fakerpc.Symbol("min_fee_bps"), fakerpc.U32(0)))
	powersOf := func(c *chain.Client) *powers { return defindexPowers(c, vault, nil) }

	r, err := ask(t, s, powersOf)
	if err != nil {
		t.Fatal(err)
	}
	says(t, r, "stop_withdrawals nobody", "send_out nobody", "set_total nobody",
		"change_fee admin 1/1 through", "change_fee operator 2/3 through", "replace_code admin 1/1 through", "move_between_strategies operator 2/3")
	if want := "Now 1.5%; the manager contract holds it between 0% and 80%"; !strings.Contains(r.Powers[3].Note, want) {
		t.Errorf("the fee: %q does not say %q", r.Powers[3].Note, want)
	}

	vaultKeeps(false)
	if r, err = ask(t, s, powersOf); err != nil {
		t.Fatal(err)
	}
	says(t, r, "stop_withdrawals nobody", "send_out nobody", "set_total nobody",
		"change_fee admin 1/1 through", "change_fee operator 2/3 through", "replace_code nobody", "move_between_strategies operator 2/3")

	// A manager contract we have not read is named, and nobody is guessed behind it.
	vaultKeeps(true)
	s.Code[managing] = xdr.Hash{9}
	if r, err = ask(t, s, powersOf); err != nil {
		t.Fatal(err)
	}
	says(t, r, "stop_withdrawals nobody", "send_out nobody", "set_total nobody",
		"change_fee contract 0/0", "replace_code contract 0/0", "move_between_strategies operator 2/3")
	if !strings.Contains(r.Powers[3].Note, "up to 90%") {
		t.Errorf("with a manager we have not read: %q", r.Powers[3].Note)
	}
}

func TestDefindexSaysWhatItsRowsLeaveOut(t *testing.T) {
	s := twoAccounts(t)
	lends, moves := fakerpc.Contract(40), fakerpc.Contract(41)
	s.Contracts[vault] = kept("Manager", fakerpc.Address(admin), "RebalanceManager", fakerpc.Address(operator), "Upgradable", fakerpc.Bool(true), "VaultFee", fakerpc.U32(150))
	s.Contracts[lends] = kept("Config", fakerpc.Map(fakerpc.Symbol("pool"), fakerpc.Address(fakerpc.Contract(42))))
	s.Contracts[moves] = kept("Config", fakerpc.Map(fakerpc.Symbol("venue"), fakerpc.List(fakerpc.Symbol("Upshift"))))
	cover := func(strategies ...string) string {
		r, err := ask(t, s, func(c *chain.Client) *powers { return defindexPowers(c, vault, strategies) })
		if err != nil {
			t.Fatal(err)
		}
		return r.PowersCover
	}

	if got := cover(lends); !strings.Contains(got, "keys of their own") || strings.Contains(got, "Upshift") {
		t.Errorf("a vault whose strategy only lends: %q", got)
	}
	// One strategy that can reach Upshift is enough, wherever it is in the list and however little is in it.
	if got := cover(lends, moves); !strings.Contains(got, "Upshift vaults") {
		t.Errorf("a vault with a strategy that can use Upshift: %q", got)
	}
}

func TestUntangledPowers(t *testing.T) {
	s := twoAccounts(t)
	s.Contracts[vault] = kept("Treasury", fakerpc.Address(operator), "Oracle", fakerpc.Address(admin))
	r, err := ask(t, s, func(c *chain.Client) *powers {
		return untangledPowers(c, vault, func() *big.Int { return big.NewInt(1250) })
	})
	if err != nil {
		t.Fatal(err)
	}
	says(t, r, "stop_withdrawals operator 2/3", "send_out operator 2/3", "set_total admin 1/1", "choose_total_setter operator 2/3", "change_fee nobody", "replace_code nobody")
	if a := r.Powers[0].Approved; a == nil || a.String() != "12.5" {
		t.Errorf("approved: %v", a)
	}
}

func TestDefaPowers(t *testing.T) {
	s := twoAccounts(t)
	s.Contracts[vault] = kept("Owner", fakerpc.Address(admin))
	r, err := ask(t, s, func(c *chain.Client) *powers { return defaPowers(c, vault) })
	if err != nil {
		t.Fatal(err)
	}
	says(t, r, "choose_pools admin 1/1", "replace_code admin 1/1")
	if r.PowersCover == "" {
		t.Error("nothing says that the pools are left out")
	}
}

func TestPowersAreSaidOnlyForCodeThatWasRead(t *testing.T) {
	s := upshift(t)
	r, err := check(t, s, "upshift")
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Powers) != 5 {
		t.Errorf("code that was read: %d powers", len(r.Powers))
	}
	s.Code[vault] = xdr.Hash{9}
	if r, err = check(t, s, "upshift"); err != nil {
		t.Fatal(err)
	}
	if len(r.Powers) != 0 || r.Powers == nil {
		t.Errorf("code that was not read: %v", r.Powers)
	}
}

func TestAnAccountThatCannotBeReadFailsTheReport(t *testing.T) {
	s := upshift(t)
	delete(s.Accounts, operator)
	if _, err := check(t, s, "upshift"); err == nil || !strings.Contains(err.Error(), operator) {
		t.Errorf("got %v", err)
	}
}
