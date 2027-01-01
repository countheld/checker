package reader

import (
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/stellar/go-stellar-sdk/xdr"

	"github.com/countheld/registry"

	"github.com/countheld/checker/internal/chain"
	"github.com/countheld/checker/internal/fakerpc"
	"github.com/countheld/checker/internal/report"
)

var (
	vault  = fakerpc.Contract(1)
	usdc   = fakerpc.Contract(2)
	other  = fakerpc.Contract(3)
	pool1  = fakerpc.Contract(4)
	pool2  = fakerpc.Contract(5)
	pool3  = fakerpc.Contract(6)
	pool4  = fakerpc.Contract(7)
	wallet = fakerpc.Account(8)
	second = fakerpc.Account(9)
	issuer = fakerpc.Account(10)
)

func say(s *fakerpc.Server, question string, v xdr.ScVal) {
	s.Calls[question] = fakerpc.Answer{Value: v}
}

func aToken(s *fakerpc.Server, contract, symbol string, decimals uint32) {
	say(s, contract+" symbol", fakerpc.Text(symbol))
	say(s, contract+" decimals", fakerpc.U32(decimals))
	name := symbol // how the network's own contract names its coin
	if symbol != "native" {
		name += ":" + issuer
	}
	say(s, contract+" name", fakerpc.Text(name))
	s.Contracts[contract] = nil
	s.Classic[contract] = true
}

func check(t *testing.T, s *fakerpc.Server, reader string, tokens ...string) (report.Report, error) {
	t.Helper()
	c := chain.New(s.URL, 0)
	defer c.Close()
	if _, ok := s.Contracts[vault]; !ok {
		s.Contracts[vault] = nil
	}
	return Read(t.Context(), c, registry.Vault{ID: "a", Name: "A", Manager: "M", Contract: vault, Reader: reader, WalletTokens: tokens})
}

func TestACodeChangeIsSaid(t *testing.T) {
	s := upshift(t)
	c := chain.New(s.URL, 0)
	defer c.Close()
	entry := registry.Vault{ID: "a", Name: "A", Manager: "M", Contract: vault, Reader: "upshift", Code: knownUpshift.HexString()}
	for _, want := range []bool{false, true} {
		r, err := Read(t.Context(), c, entry)
		if err != nil {
			t.Fatal(err)
		}
		if r.CodeChanged != want || r.Code != s.Code[vault].HexString() {
			t.Errorf("code %s, changed %v, want changed %v", r.Code, r.CodeChanged, want)
		}
		s.Code[vault] = xdr.Hash{9}
	}
}

func amounts(t *testing.T, r report.Report, claimed, inContract, inWallets, notShown string) {
	t.Helper()
	got := []string{r.Claimed.String(), r.InContract.String(), r.InWallets.String(), r.NotShown.String()}
	if want := []string{claimed, inContract, inWallets, notShown}; !slices.Equal(got, want) {
		t.Errorf("claimed, in contract, in wallets, not shown: got %v, want %v", got, want)
	}
}

func upshift(t *testing.T) *fakerpc.Server {
	s := fakerpc.New(t)
	aToken(s, usdc, "USDC", 2)
	aToken(s, other, "OTH", 3)
	say(s, vault+" query_asset", fakerpc.Address(usdc))
	say(s, vault+" get_subaccounts", fakerpc.List(fakerpc.Address(wallet), fakerpc.Address(second)))
	say(s, vault+" total_assets", fakerpc.Number(100000))
	say(s, usdc+" balance "+vault, fakerpc.Number(10050))
	say(s, usdc+" balance "+wallet, fakerpc.Number(20000))
	s.Calls[usdc+" balance "+second] = fakerpc.Answer{Fail: fakerpc.NoTrustline}
	say(s, other+" balance "+wallet, fakerpc.Number(0))
	say(s, other+" balance "+second, fakerpc.Number(1500))
	lendingPools(s, wallet, second)
	s.Contracts[vault] = kept("Admin", fakerpc.Address(admin), "Operator", fakerpc.Address(operator))
	s.Accounts[admin] = fakerpc.Keys{Own: 1}
	s.Accounts[operator] = fakerpc.Keys{Own: 1}
	say(s, vault+" is_paused", fakerpc.Bool(false))
	s.Code[vault] = knownUpshift
	say(s, vault+" get_deployed_assets", fakerpc.Number(89950))
	return s
}

func TestUpshift(t *testing.T) {
	r, err := check(t, upshift(t), "upshift", other)
	if err != nil {
		t.Fatal(err)
	}
	amounts(t, r, "1000", "100.5", "200", "699.5")
	if r.Asset.Symbol != "USDC" || r.Ledger != 100 || r.Time.Unix() != 1_800_000_000 {
		t.Errorf("got %+v", r)
	}
	if len(r.AlsoSeen) != 1 || r.AlsoSeen[0].Wallet != second || r.AlsoSeen[0].Amount.String() != "1.5" || r.AlsoSeen[0].Token.Symbol != "OTH" {
		t.Errorf("also seen: %+v", r.AlsoSeen)
	}
}

func TestTheSameMoneyIsCountedOnce(t *testing.T) {
	s := upshift(t)
	say(s, vault+" get_subaccounts", fakerpc.List(fakerpc.Address(wallet), fakerpc.Address(vault), fakerpc.Address(wallet)))
	r, err := check(t, s, "upshift")
	if err != nil {
		t.Fatal(err)
	}
	amounts(t, r, "1000", "100.5", "200", "699.5")
	if !slices.Equal(r.Wallets, []string{wallet}) {
		t.Errorf("wallets: %v", r.Wallets)
	}
}

func TestStellarsOwnCoinIsCalledXLM(t *testing.T) {
	s := upshift(t)
	aToken(s, usdc, "native", 2)
	if r, err := check(t, s, "upshift"); err != nil || r.Asset.Symbol != "XLM" {
		t.Errorf("got %q, %v", r.Asset.Symbol, err)
	}
}

func TestAnyFailedReadFailsTheReport(t *testing.T) {
	for question := range upshift(t).Calls {
		if question == usdc+" balance "+second || question == other+" name" {
			continue // already a refusal, and a fine one; and only the vault's own token is asked its name
		}
		s := upshift(t)
		s.Calls[question] = fakerpc.Answer{Fail: "HostError: Error(WasmVm, InvalidAction)"}
		if r, err := check(t, s, "upshift", other); err == nil {
			t.Errorf("no error when %q fails, and got %+v", question, r)
		}
	}
}

// Any token can call itself USDC, so the report says which one it is.
func TestWhichTokenIsCounted(t *testing.T) {
	s := upshift(t)
	r, err := check(t, s, "upshift")
	if err != nil || r.Asset.StellarAsset != "USDC:"+issuer {
		t.Errorf("a Stellar asset: got %q, %v", r.Asset.StellarAsset, err)
	}
	s = upshift(t)
	s.Classic[usdc] = false // it runs its own code, and may say it is anything
	say(s, usdc+" name", fakerpc.Text("USDC:"+issuer))
	say(s, usdc+" balance "+second, fakerpc.Number(0))
	r, err = check(t, s, "upshift")
	if err != nil || r.Asset.StellarAsset != "" || r.Asset.Symbol != "USDC" {
		t.Errorf("a token with its own code: got %q, %v", r.Asset.StellarAsset, err)
	}
}

// The time on a report is when its ledger closed, so that one can be checked against the other.
func TestTheTimeIsThatOfTheLedger(t *testing.T) {
	s := upshift(t)
	s.Ledger = func(int) uint32 { return 50 }
	r, err := check(t, s, "upshift")
	if err != nil || r.Ledger != 50 || !r.Time.Equal(s.ClosedAt(50)) {
		t.Errorf("ledger %d at %v, %v", r.Ledger, r.Time, err)
	}
}

func TestStrangeDecimalsAreRefused(t *testing.T) {
	s := upshift(t)
	aToken(s, usdc, "USDC", 39)
	if _, err := check(t, s, "upshift"); err == nil || !strings.Contains(err.Error(), "decimals") {
		t.Errorf("got %v", err)
	}
}

func TestEveryVaultInTheRegistryHasAReader(t *testing.T) {
	vaults, err := registry.All()
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range vaults {
		if finders[v.Reader] == nil {
			t.Errorf("%s needs a reader called %q", v.ID, v.Reader)
		}
	}
	if _, err := check(t, fakerpc.New(t), "nope"); err == nil {
		t.Error("an unknown reader was accepted")
	}
}

// A vault's admin can name any address as a wallet. A contract, such as a lending pool, holds other people's money.
func TestAContractNamedAsAWalletIsNotCounted(t *testing.T) {
	s := upshift(t)
	say(s, vault+" get_subaccounts", fakerpc.List(fakerpc.Address(wallet), fakerpc.Address(pool4), fakerpc.Address(second)))
	say(s, usdc+" balance "+pool4, fakerpc.Number(500_000_000))
	say(s, other+" balance "+pool4, fakerpc.Number(0))
	r, err := check(t, s, "upshift", other)
	if err != nil {
		t.Fatal(err)
	}
	amounts(t, r, "1000", "100.5", "200", "699.5")
	if !slices.Equal(r.Wallets, []string{wallet, second}) {
		t.Errorf("wallets: %v", r.Wallets)
	}
}

// The site cannot show an amount below zero, so one vault that gives one must fail on its own.
func TestAnAmountBelowZeroIsAnError(t *testing.T) {
	for _, question := range []string{
		vault + " total_assets", vault + " get_deployed_assets", usdc + " balance " + vault, usdc + " balance " + wallet,
		other + " balance " + second,
	} {
		s := upshift(t)
		say(s, question, fakerpc.Number(-1))
		if r, err := check(t, s, "upshift", other); err == nil || !strings.Contains(err.Error(), "below zero") {
			t.Errorf("%q: got %+v, %v", question, r, err)
		}
	}
}

// A Stellar asset's contract says its issuer holds the largest number there is. Anyone can name the issuer as a wallet.
func TestTheIssuerHoldsNoneOfItsOwnToken(t *testing.T) {
	s := upshift(t)
	say(s, vault+" get_subaccounts", fakerpc.List(fakerpc.Address(wallet), fakerpc.Address(second), fakerpc.Address(issuer)))
	say(s, usdc+" balance "+issuer, fakerpc.Number(math.MaxInt64))
	say(s, other+" balance "+issuer, fakerpc.Number(math.MaxInt64))
	lendingPools(s, wallet, second, issuer)
	r, err := check(t, s, "upshift", other)
	if err != nil {
		t.Fatal(err)
	}
	amounts(t, r, "1000", "100.5", "200", "699.5")
	if len(r.AlsoSeen) != 1 || r.AlsoSeen[0].Wallet != second {
		t.Errorf("also seen: %+v", r.AlsoSeen)
	}
}

// Someone else can really hold that many, when the issuer sent them all.
func TestOnlyTheIssuerIsTakenToHoldNone(t *testing.T) {
	s := upshift(t)
	say(s, usdc+" balance "+wallet, fakerpc.Number(math.MaxInt64))
	r, err := check(t, s, "upshift")
	if err != nil || r.InWallets.String() != "92233720368547758.07" {
		t.Errorf("got %s, %v", r.InWallets, err)
	}
}

// An entry can list the vault's own token among those to look for. Its balances are already counted.
func TestTheVaultsOwnTokenIsNotAlsoSeen(t *testing.T) {
	r, err := check(t, upshift(t), "upshift", usdc, other)
	if err != nil {
		t.Fatal(err)
	}
	amounts(t, r, "1000", "100.5", "200", "699.5")
	if len(r.AlsoSeen) != 1 || r.AlsoSeen[0].Token.Symbol != "OTH" {
		t.Errorf("also seen: %+v", r.AlsoSeen)
	}
}

// A token names itself. A name with a new line in it could write a false row under the true ones.
func TestAHostileSymbolIsRefused(t *testing.T) {
	for name, symbol := range map[string]string{
		"a false row":         "USDC\n  Not shown   0.00",
		"text read backwards": "USDC\u202e",
		"a terminal code":     "USDC\x1b[2J",
		"very long":           strings.Repeat("A", 33),
		"nothing":             "",
	} {
		s := upshift(t)
		say(s, usdc+" symbol", fakerpc.Text(symbol))
		if _, err := check(t, s, "upshift"); err == nil {
			t.Errorf("%s was taken", name)
		}
	}
}

// A contract whose rent ran out is put away by the network until someone restores it. The report says so.
func TestAnArchivedVaultIsReportedAsArchived(t *testing.T) {
	for until, archived := range map[uint32]bool{0: true, 99: true, 100: false, 5000: false} {
		s := upshift(t) // the fake server is at ledger 100
		s.LiveUntil[vault] = until
		r, err := check(t, s, "upshift")
		if err != nil || r.Archived != archived {
			t.Errorf("paid up to ledger %d: archived %v, %v", until, r.Archived, err)
		}
	}
}
