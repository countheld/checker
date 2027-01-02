// Command checker compares what a Stellar vault claims to hold with what the chain shows.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/countheld/registry"

	"github.com/countheld/checker/internal/chain"
	"github.com/countheld/checker/internal/reader"
	"github.com/countheld/checker/internal/report"
)

const (
	publicRPC    = "https://mainnet.sorobanrpc.com"
	timePerVault = 2 * time.Minute
	askEvery     = 250 * time.Millisecond // the public server turns away faster callers
	// maxBehind is how old the ledger of a reading may be. Reading a vault takes far less.
	maxBehind = 10 * time.Minute
)

func main() {
	rpc := flag.String("rpc", publicRPC, "Stellar mainnet RPC server to read from")
	asJSON := flag.Bool("json", false, "print JSON instead of text")
	out := flag.String("out", "", "write to this file instead of the screen")
	flag.Usage = func() {
		fmt.Fprint(flag.CommandLine.Output(), "Usage: checker [options] [vault id ...]\n\nWith no id, it checks every vault in the registry.\n\n")
		flag.PrintDefaults()
	}
	flag.Parse()
	vaults, err := registry.All()
	if err == nil {
		vaults, err = pick(vaults, flag.Args())
	}
	if err == nil {
		err = to(*out, func(w io.Writer) error { return run(w, *rpc, askEvery, time.Now, vaults, *asJSON) })
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "checker:", err)
		os.Exit(1)
	}
}

// to gives job the screen, or the file when one is named. A shell can save what a program prints in another text
// encoding, as Windows PowerShell does, so a file for another program to read is best written here.
func to(path string, job func(io.Writer) error) error {
	if path == "" {
		return job(os.Stdout)
	}
	file, err := os.Create(path)
	if err != nil {
		return err
	}
	return errors.Join(job(file), file.Close())
}

// pick returns the vaults with the given ids, or all of them when there are none.
func pick(vaults []registry.Vault, ids []string) ([]registry.Vault, error) {
	if len(ids) == 0 {
		return vaults, nil
	}
	var picked []registry.Vault
	for _, id := range ids {
		i := slices.IndexFunc(vaults, func(v registry.Vault) bool { return v.ID == id })
		if i < 0 {
			var known []string
			for _, v := range vaults {
				known = append(known, v.ID)
			}
			return nil, fmt.Errorf("no vault called %q. The registry has: %s", id, strings.Join(known, ", "))
		}
		picked = append(picked, vaults[i])
	}
	return picked, nil
}

// result is one vault in the JSON output: a report, or the reason there is none.
type result struct {
	ID     string         `json:"id"`
	Report *report.Report `json:"report,omitempty"`
	Error  string         `json:"error,omitempty"`
}

// current refuses a reading from a ledger that is not recent. A server that has fallen behind answers all the same, with
// figures that were true once.
func current(read, now time.Time) error {
	if behind := now.Sub(read); behind > maxBehind {
		return fmt.Errorf("the server is behind: it answered from a ledger that closed %s ago. Ask another with -rpc, "+
			"or check this computer's clock", behind.Round(time.Second))
	}
	return nil
}

// run checks the vaults and prints what it found. A vault that cannot be read does not stop the others, but it does
// make run return an error at the end.
func run(w io.Writer, rpc string, gap time.Duration, now func() time.Time, vaults []registry.Vault, asJSON bool) error {
	c := chain.New(rpc, gap)
	defer c.Close()
	results := []result{}
	unread := 0
	for i, v := range vaults {
		ctx, cancel := context.WithTimeout(context.Background(), timePerVault)
		r, err := reader.Read(ctx, c, v)
		cancel()
		if err == nil {
			err = current(r.Time, now())
		}
		if err != nil {
			unread++
			results = append(results, result{ID: v.ID, Error: err.Error()})
		} else {
			results = append(results, result{ID: v.ID, Report: &r})
		}
		if asJSON {
			continue
		}
		if i > 0 {
			fmt.Fprintln(w)
		}
		if err != nil {
			fmt.Fprintf(w, "%s, by %s\n  Could not read: %v\n", v.Name, v.Manager, err)
		} else if err := r.Write(w); err != nil {
			return err
		}
	}
	if asJSON {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		if err := enc.Encode(results); err != nil {
			return err
		}
	}
	if unread > 0 {
		return fmt.Errorf("%d of %d vaults could not be read", unread, len(vaults))
	}
	return nil
}
