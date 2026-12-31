package reader

import (
	"slices"
	"testing"

	"github.com/stellar/go-stellar-sdk/strkey"
	"github.com/stellar/go-stellar-sdk/xdr"

	"github.com/countheld/checker/internal/fakerpc"
	"github.com/countheld/checker/internal/report"
)

// announced is a token saying that something moved, or was made.
func announced(token, name string, parties ...string) fakerpc.Event {
	e := fakerpc.Event{Contract: token, Name: name, Ledger: 90, Value: fakerpc.Number(1)}
	for _, p := range parties {
		e.Topics = append(e.Topics, fakerpc.Address(p))
	}
	return e
}

func contractNumber(n byte) string {
	return strkey.MustEncode(strkey.VersionByteContract, append(make([]byte, 31), n))
}

// A token can be made for a wallet by somebody else, so the wallet never does anything with it. It was once missed.
func TestATokenNobodyListedIsReported(t *testing.T) {
	made, moved, sentAway := contractNumber(1), contractNumber(2), contractNumber(3)
	s := upshift(t)
	s.Events = []fakerpc.Event{
		announced(made, "mint", wallet),
		announced(moved, "transfer", second, wallet),
		announced(moved, "transfer", second, wallet),
		announced(sentAway, "transfer", wallet, contractNumber(9)),
		announced(usdc, "transfer", second, wallet),       // the vault's own asset is counted
		announced(other, "mint", second),                  // listed
		announced(vault, "mint", second),                  // the vault's own shares are not money behind it
		announced(nativeCoin, "transfer", second, wallet), // pays the fees
	}
	r, err := check(t, s, "upshift", other)
	if err != nil {
		t.Fatal(err)
	}
	want := []report.Arrival{{Token: made, Wallet: wallet}, {Token: moved, Wallet: wallet}}
	if !slices.Equal(r.Unlisted, want) {
		t.Errorf("got %v, want %v", r.Unlisted, want)
	}
}

// A vault can name any number of wallets, and a server takes only so many questions at once.
func TestEveryWalletIsAskedAbout(t *testing.T) {
	s := upshift(t)
	var wallets []xdr.ScVal
	var last string
	for n := range byte(20) {
		last = strkey.MustEncode(strkey.VersionByteAccountID, append(make([]byte, 31), n))
		wallets = append(wallets, fakerpc.Address(last))
		say(s, usdc+" balance "+last, fakerpc.Number(0))
		lendingPools(s, last)
	}
	say(s, vault+" get_subaccounts", fakerpc.List(wallets...))
	s.Events = []fakerpc.Event{announced(contractNumber(1), "mint", last)}
	r, err := check(t, s, "upshift")
	if err != nil || len(r.Unlisted) != 1 || r.Unlisted[0].Wallet != last {
		t.Errorf("got %v, %v", r.Unlisted, err)
	}
}
