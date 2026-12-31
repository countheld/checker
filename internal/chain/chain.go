// Package chain reads contracts on Stellar through an RPC server. It never signs or sends anything.
//
// A read that fails is an error, never a zero: a total must not look empty because we could not look.
package chain

import (
	"context"
	"errors"
	"fmt"
	"math"
	"math/big"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/stellar/go-stellar-sdk/clients/rpcclient"
	protocol "github.com/stellar/go-stellar-sdk/protocols/rpc"
	"github.com/stellar/go-stellar-sdk/txnbuild"
	"github.com/stellar/go-stellar-sdk/xdr"
	"golang.org/x/sync/errgroup"
)

const (
	// nobody is the account with an all-zero key. A read needs a source account, but nobody has to own it.
	nobody = "GAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAWHF"

	maxParallel = 8
	maxTries    = 8
)

// Client reads from one RPC server.
type Client struct {
	rpc   *rpcclient.Client
	pause time.Duration // wait between tries in OneMoment
}

// New returns a client for the RPC server at url. It leaves at least gap between two requests.
func New(url string, gap time.Duration) *Client {
	web := &http.Client{Transport: &polite{next: http.DefaultTransport, gap: gap, wait: 2 * time.Second}}
	return &Client{rpc: rpcclient.NewClient(url, web), pause: time.Second}
}

// Close frees the client's connection.
func (c *Client) Close() error { return c.rpc.Close() }

// Read is one question to the network. It keeps the answer itself and returns what was seen.
type Read func(context.Context) (Seen, error)

// Seen is a raw answer and the ledger it was true at.
type Seen struct {
	Ledger uint32
	Raw    string
}

// All runs the reads side by side. Their answers may come from different ledgers.
func (c *Client) All(ctx context.Context, reads ...Read) error {
	_, err := run(ctx, reads)
	return err
}

// OneMoment runs the reads until all the answers were true at the same time, and returns that ledger. Without this,
// a deposit between two reads would look like money that does not add up.
//
// Either every answer comes from one ledger, or two full rounds in a row gave the same answers. The second way is for
// vaults with too many places to look in before the next ledger. It cannot work when an answer grows with every ledger,
// as a lending pool's rates do, and then only the first way is left.
//
// steady are reads whose answers seldom change. They are asked before and after the others instead of among them, so
// that less has to fit into one ledger. The same answer before and after is taken to have held at the moment between.
func (c *Client) OneMoment(ctx context.Context, reads, steady []Read) (uint32, error) {
	was, err := run(ctx, steady)
	if err != nil {
		return 0, err
	}
	var before []Seen
	for try := range maxTries {
		if try > 0 {
			select {
			case <-ctx.Done():
				return 0, ctx.Err()
			case <-time.After(c.pause):
			}
		}
		now, err := run(ctx, reads)
		if err != nil {
			return 0, err
		}
		moment, found := together(before, now)
		before = now
		if !found {
			continue
		}
		is, err := run(ctx, steady)
		if err != nil {
			return 0, err
		}
		if held(was, is, moment) {
			return moment, nil
		}
		was, before = is, nil // rounds from before this cannot be matched with what was just read
	}
	return 0, fmt.Errorf("the numbers kept changing while we read them, in %d tries", maxTries)
}

// together says whether the answers of the last round, or of the last two, were all true at one ledger, and which.
func together(before, now []Seen) (uint32, bool) {
	if first, last := span(now); first == last {
		return first, true
	}
	if before != nil && slices.EqualFunc(before, now, func(a, b Seen) bool { return a.Raw == b.Raw }) {
		_, last := span(before)
		return last, true
	}
	return 0, false
}

// held says whether every answer was the same before the moment as after it.
func held(was, is []Seen, moment uint32) bool {
	return slices.EqualFunc(was, is, func(a, b Seen) bool {
		return a.Raw == b.Raw && a.Ledger <= moment && b.Ledger >= moment
	})
}

func run(ctx context.Context, reads []Read) ([]Seen, error) {
	seen := make([]Seen, len(reads))
	group, ctx := errgroup.WithContext(ctx)
	group.SetLimit(maxParallel)
	for i, read := range reads {
		group.Go(func() (err error) {
			seen[i], err = read(ctx)
			return err
		})
	}
	return seen, group.Wait()
}

// span returns the lowest and highest ledger of the answers.
func span(seen []Seen) (first, last uint32) {
	for i, s := range seen {
		if i == 0 || s.Ledger < first {
			first = s.Ledger
		}
		last = max(last, s.Ledger)
	}
	return first, last
}

// Answer reads a contract function and decodes what it returns.
func Answer[T any](c *Client, into *T, decode func(xdr.ScVal) (T, error), contract, function string, args ...xdr.ScVal) Read {
	return func(ctx context.Context) (Seen, error) {
		v, seen, err := c.call(ctx, contract, function, args)
		if err != nil {
			return Seen{}, err
		}
		decoded, err := decode(v)
		if err != nil {
			return Seen{}, fmt.Errorf("%s on %s: %w", function, contract, err)
		}
		*into = decoded
		return seen, nil
	}
}

// Number reads a contract function that returns a whole number.
func (c *Client) Number(into **big.Int, contract, function string, args ...xdr.ScVal) Read {
	return Answer(c, into, Number, contract, function, args...)
}

// Address reads a contract function that returns an address.
func (c *Client) Address(into *string, contract, function string) Read {
	return Answer(c, into, Address, contract, function)
}

// Addresses reads a contract function that returns a list of addresses.
func (c *Client) Addresses(into *[]string, contract, function string) Read {
	return Answer(c, into, Addresses, contract, function)
}

// Text reads a contract function that returns text.
func (c *Client) Text(into *string, contract, function string) Read {
	return Answer(c, into, Text, contract, function)
}

// The errors a classic asset's contract gives for an account that holds none of the asset.
const (
	noTrustline = "13" // the account never agreed to hold the asset
	noAccount   = "6"  // the account does not exist, which is how it shows for the network's own coin
)

// unlimited is what a Stellar asset's contract says its issuer holds: the largest number it has.
var unlimited = big.NewInt(math.MaxInt64)

// StellarAsset says which Stellar asset a token is, as "code:issuer" or "native", or nothing for a token that runs its
// own code. Only the network's own contract for an asset can be believed about this: any other can answer with any name.
func (c *Client) StellarAsset(ctx context.Context, token string) (string, error) {
	instances, _, err := c.instances(ctx, []string{token})
	if err != nil {
		return "", err
	}
	if instances[token].Executable.Type != xdr.ContractExecutableTypeContractExecutableStellarAsset {
		return "", nil
	}
	var name string
	_, err = c.Text(&name, token, "name")(ctx)
	return name, err
}

// Balance reads how much of a token an address holds. The issuer of a Stellar asset holds none of it, whatever the
// asset's contract says.
func (c *Client) Balance(into **big.Int, token, holder string) Read {
	return func(ctx context.Context) (Seen, error) {
		who, err := AddressValue(holder)
		if err != nil {
			return Seen{}, err
		}
		seen, err := c.Number(into, token, "balance", who)(ctx)
		if err == nil && (*into).Sign() < 0 {
			return Seen{}, fmt.Errorf("balance on %s: %s has %s, which is below zero", token, holder, *into)
		}
		if err == nil && (*into).Cmp(unlimited) == 0 {
			asset, err := c.StellarAsset(ctx, token)
			if err != nil {
				return Seen{}, err
			}
			if _, issuer, ok := strings.Cut(asset, ":"); ok && issuer == holder {
				*into = new(big.Int)
			}
		}
		var refused *RefusedError
		if !errors.As(err, &refused) || (refused.Code != noTrustline && refused.Code != noAccount) {
			return seen, err
		}
		// Only for a classic asset do these codes mean "holds none". Other tokens may use them for anything.
		instances, ledger, readErr := c.instances(ctx, []string{token})
		if readErr != nil {
			return Seen{}, readErr
		}
		if instances[token].Executable.Type != xdr.ContractExecutableTypeContractExecutableStellarAsset {
			return Seen{}, err
		}
		*into = new(big.Int)
		return Seen{Ledger: ledger, Raw: refused.Code}, nil
	}
}

// RefusedError is a contract saying no.
type RefusedError struct {
	Contract, Function string
	Code               string // the contract's own error number, if it gave one
	Reason             string
}

func (e *RefusedError) Error() string {
	return fmt.Sprintf("%s on %s was refused: %s", e.Function, e.Contract, e.Reason)
}

var (
	contractCode = regexp.MustCompile(`Error\(Contract, #(\d+)\)`)
	firstLine    = regexp.MustCompile(`^[^\n]*`)
)

func (c *Client) call(ctx context.Context, contract, function string, args []xdr.ScVal) (xdr.ScVal, Seen, error) {
	var none xdr.ScVal
	fail := func(err error) (xdr.ScVal, Seen, error) {
		return none, Seen{}, fmt.Errorf("%s on %s: %w", function, contract, err)
	}
	to, err := AddressValue(contract)
	if err != nil {
		return none, Seen{}, err
	}
	tx, err := txnbuild.NewTransaction(txnbuild.TransactionParams{
		SourceAccount: &txnbuild.SimpleAccount{AccountID: nobody},
		Operations: []txnbuild.Operation{&txnbuild.InvokeHostFunction{HostFunction: xdr.HostFunction{
			Type: xdr.HostFunctionTypeHostFunctionTypeInvokeContract,
			InvokeContract: &xdr.InvokeContractArgs{
				ContractAddress: *to.Address, FunctionName: xdr.ScSymbol(function), Args: args,
			},
		}}},
		BaseFee:       txnbuild.MinBaseFee,
		Preconditions: txnbuild.Preconditions{TimeBounds: txnbuild.NewInfiniteTimeout()},
	})
	if err != nil {
		return fail(err)
	}
	envelope, err := tx.Base64()
	if err != nil {
		return fail(err)
	}
	resp, err := c.rpc.SimulateTransaction(ctx, protocol.SimulateTransactionRequest{Transaction: envelope})
	if err != nil {
		return fail(fmt.Errorf("asking the RPC server: %w", err))
	}
	if resp.Error != "" {
		refused := &RefusedError{Contract: contract, Function: function, Reason: firstLine.FindString(resp.Error)}
		if m := contractCode.FindStringSubmatch(refused.Reason); m != nil {
			refused.Code = m[1]
		}
		return none, Seen{}, refused
	}
	if len(resp.Results) != 1 || resp.Results[0].ReturnValueXDR == nil {
		return fail(errors.New("the RPC server returned no result"))
	}
	var v xdr.ScVal
	if err := xdr.SafeUnmarshalBase64(*resp.Results[0].ReturnValueXDR, &v); err != nil {
		return fail(err)
	}
	return v, Seen{Ledger: resp.LatestLedger, Raw: *resp.Results[0].ReturnValueXDR}, nil
}
