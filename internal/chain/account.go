package chain

import (
	"context"
	"fmt"
	"slices"
	"strconv"

	protocol "github.com/stellar/go-stellar-sdk/protocols/rpc"
	"github.com/stellar/go-stellar-sdk/xdr"
)

// Keys is how an account signs for a contract call.
type Keys struct {
	Needed int // how few of the keys together are enough, or zero when all of them together are not
	Held   int // how many keys can sign
}

// Keys reads who can sign for an account. A contract call asks for the account's middle threshold.
func (c *Client) Keys(into *Keys, account string) Read {
	return func(ctx context.Context) (Seen, error) {
		fail := func(err error) (Seen, error) { return Seen{}, fmt.Errorf("the keys of %s: %w", account, err) }
		id, err := xdr.AddressToAccountId(account)
		if err != nil {
			return fail(err)
		}
		key, err := xdr.MarshalBase64(xdr.LedgerKey{Type: xdr.LedgerEntryTypeAccount, Account: &xdr.LedgerKeyAccount{AccountId: id}})
		if err != nil {
			return fail(err)
		}
		resp, err := c.rpc.GetLedgerEntries(ctx, protocol.GetLedgerEntriesRequest{Keys: []string{key}})
		if err != nil {
			return fail(fmt.Errorf("asking the RPC server: %w", err))
		}
		if len(resp.Entries) != 1 {
			return fail(fmt.Errorf("the account was not found"))
		}
		var data xdr.LedgerEntryData
		if err := xdr.SafeUnmarshalBase64(resp.Entries[0].DataXDR, &data); err != nil {
			return fail(err)
		}
		entry, ok := data.GetAccount()
		if !ok {
			return fail(fmt.Errorf("asked for an account and got %s", data.Type))
		}
		*into = signing(entry)
		return Seen{Ledger: resp.LatestLedger, Raw: strconv.Itoa(into.Needed) + " " + strconv.Itoa(into.Held)}, nil
	}
}

// signing counts an account's keys. Only a key can sign a contract call: the other kinds of signer an account can
// list, such as the hash of a secret, cannot.
func signing(a xdr.AccountEntry) Keys {
	var weights []int
	if own := int(a.Thresholds[0]); own > 0 {
		weights = append(weights, own)
	}
	for _, s := range a.Signers {
		if s.Key.Type == xdr.SignerKeyTypeSignerKeyTypeEd25519 && s.Weight > 0 {
			weights = append(weights, int(s.Weight))
		}
	}
	slices.SortFunc(weights, func(a, b int) int { return b - a })
	keys := Keys{Held: len(weights)}
	enough := max(int(a.Thresholds[2]), 1)
	total := 0
	for i, weight := range weights {
		if total += weight; total >= enough {
			keys.Needed = i + 1
			break
		}
	}
	return keys
}
