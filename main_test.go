package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/countheld/registry"

	"github.com/countheld/checker/internal/fakerpc"
)

func TestPick(t *testing.T) {
	all := []registry.Vault{{ID: "a"}, {ID: "b"}, {ID: "c"}}
	if got, err := pick(all, nil); err != nil || len(got) != 3 {
		t.Errorf("no ids: got %v, %v", got, err)
	}
	if got, err := pick(all, []string{"c", "a"}); err != nil || len(got) != 2 || got[0].ID != "c" || got[1].ID != "a" {
		t.Errorf("two ids: got %v, %v", got, err)
	}
	if _, err := pick(all, []string{"a", "x"}); err == nil || !strings.Contains(err.Error(), "a, b, c") {
		t.Errorf("unknown id: got %v", err)
	}
}

func TestWritingToAFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "out.json")
	failed := errors.New("one vault could not be read")
	err := to(path, func(w io.Writer) error {
		fmt.Fprint(w, "[]")
		return failed
	})
	// What was found is kept when a vault could not be read, and the failure is still reported.
	if got, readErr := os.ReadFile(path); !errors.Is(err, failed) || readErr != nil || string(got) != "[]" {
		t.Errorf("got %v, %q, %v", err, got, readErr)
	}
	if err := to(filepath.Join(path, "no"), func(io.Writer) error { return nil }); err == nil {
		t.Error("no error for a file that cannot be made")
	}
}

// atTheTip is a clock that agrees with the fake chain.
func atTheTip() time.Time { return time.Unix(1_800_000_000, 0) }

// A server that stopped following the network still answers, with figures that were true once. They must not pass for
// a reading of the vault as it is.
func TestAServerThatIsBehindIsNotBelieved(t *testing.T) {
	url, vaults := twoVaults(t)
	for _, tt := range []struct {
		late time.Duration
		read bool
	}{{maxBehind, true}, {maxBehind + time.Second, false}, {3 * time.Hour, false}, {-time.Hour, true}} {
		var out bytes.Buffer
		// The fake chain's latest ledger, 100, closed at 1,800,000,000.
		now := func() time.Time { return atTheTip().Add(tt.late) }
		err := run(&out, url, 0, now, vaults[1:], false)
		if read := err == nil && strings.Contains(out.String(), "Claimed"); read != tt.read {
			t.Errorf("%s after the server's newest ledger: %v\n%s", tt.late, err, out.String())
		}
		if !tt.read && !strings.Contains(out.String(), "the server is behind") {
			t.Errorf("does not say why:\n%s", out.String())
		}
	}
}

// twoVaults is a chain with one vault that can be read and one that cannot.
func twoVaults(t *testing.T) (url string, vaults []registry.Vault) {
	s := fakerpc.New(t)
	good, bad, token := fakerpc.Contract(1), fakerpc.Contract(2), fakerpc.Contract(3)
	s.Calls = map[string]fakerpc.Answer{
		token + " symbol":             {Value: fakerpc.Text("USDC")},
		token + " decimals":           {Value: fakerpc.U32(2)},
		good + " query_asset":         {Value: fakerpc.Address(token)},
		good + " get_subaccounts":     {Value: fakerpc.List()},
		good + " total_assets":        {Value: fakerpc.Number(500)},
		good + " get_deployed_assets": {Value: fakerpc.Number(0)},
		token + " balance " + good:    {Value: fakerpc.Number(500)},
	}
	s.Contracts[good] = nil
	s.Contracts[token] = nil
	return s.URL, []registry.Vault{
		{ID: "bad", Name: "Bad", Manager: "M", Contract: bad, Reader: "upshift"},
		{ID: "good", Name: "Good", Manager: "M", Contract: good, Reader: "upshift"},
	}
}

func TestOneUnreadableVaultDoesNotHideTheOthers(t *testing.T) {
	url, vaults := twoVaults(t)
	var out bytes.Buffer
	err := run(&out, url, 0, atTheTip, vaults, false)
	if err == nil || !strings.Contains(err.Error(), "1 of 2") {
		t.Errorf("got %v", err)
	}
	bad, good, ok := strings.Cut(out.String(), "\n\n")
	if !ok || !strings.Contains(bad, "Could not read") || strings.Contains(bad, "Claimed") || !strings.Contains(good, "5.00 USDC") {
		t.Errorf("got:\n%s", out.String())
	}
	if err := run(&out, url, 0, atTheTip, vaults[1:], false); err != nil {
		t.Errorf("only the good vault: %v", err)
	}
}

func TestJSON(t *testing.T) {
	url, vaults := twoVaults(t)
	var out bytes.Buffer
	if err := run(&out, url, 0, atTheTip, vaults, true); err == nil {
		t.Error("no error for the vault that cannot be read")
	}
	var got []struct {
		ID, Error string
		Report    *struct{ Claimed string }
	}
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("%v in:\n%s", err, out.String())
	}
	if len(got) != 2 || got[0].Error == "" || got[0].Report != nil || got[1].Error != "" || got[1].Report.Claimed != "5" {
		t.Errorf("got %+v", got)
	}
}
