package chain

import (
	"cmp"
	"context"
	"encoding/base64"
	"fmt"
	"slices"

	protocol "github.com/stellar/go-stellar-sdk/protocols/rpc"
	"github.com/stellar/go-stellar-sdk/xdr"
)

// Arrival is a token that moved to a wallet, or was made for it.
type Arrival struct{ Token, Wallet string }

// Arrivals lists each token that arrived at one of the wallets, as far back as the server keeps events, up to ledger
// upTo. Every token announces "transfer" and "mint", so this finds tokens nobody here has heard of.
func (c *Client) Arrivals(ctx context.Context, wallets []string, upTo uint32) ([]Arrival, error) {
	start, _, err := c.kept(ctx)
	if err != nil {
		return nil, err
	}
	var patterns []protocol.TopicFilter
	linked := map[string]string{} // the wallet as a topic -> its address
	for _, wallet := range wallets {
		address, err := AddressValue(wallet)
		if err != nil {
			return nil, err
		}
		to, err := address.MarshalBinary()
		if err != nil {
			return nil, err
		}
		linked[base64.StdEncoding.EncodeToString(to)] = wallet
		for _, shape := range []struct {
			name    string
			between bool // whether someone else is named before the wallet
		}{{"transfer", true}, {"mint", false}, {"mint", true}} {
			pattern, err := toWallet(shape.name, shape.between, to)
			if err != nil {
				return nil, err
			}
			patterns = append(patterns, pattern)
		}
	}
	var filters []protocol.EventFilter
	for some := range slices.Chunk(patterns, protocol.MaxTopicsLimit) {
		filters = append(filters, protocol.EventFilter{Topics: some})
	}
	found := map[Arrival]bool{}
	for some := range slices.Chunk(filters, protocol.MaxFiltersLimit) {
		request := protocol.GetEventsRequest{
			StartLedger: start, Filters: some, Pagination: &protocol.PaginationOptions{Limit: eventPage},
		}
		err := c.eachEvent(ctx, request, upTo, func(e protocol.EventInfo) error {
			// The wallet is the last of the first two topics after the name that is one of ours.
			for i := min(len(e.TopicXDR), 3) - 1; i > 0; i-- {
				if wallet, ok := linked[e.TopicXDR[i]]; ok {
					found[Arrival{e.ContractID, wallet}] = true
					break
				}
			}
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("the events of tokens arriving: %w", err)
		}
	}
	list := make([]Arrival, 0, len(found))
	for a := range found {
		list = append(list, a)
	}
	slices.SortFunc(list, func(a, b Arrival) int {
		return cmp.Or(cmp.Compare(a.Token, b.Token), cmp.Compare(a.Wallet, b.Wallet))
	})
	return list, nil
}

// toWallet asks for events called name whose next topic, or the one after, is the wallet.
func toWallet(name string, between bool, wallet []byte) (protocol.TopicFilter, error) {
	symbol := xdr.ScSymbol(name)
	topic, err := xdr.ScVal{Type: xdr.ScValTypeScvSymbol, Sym: &symbol}.MarshalBinary()
	if err != nil {
		return nil, err
	}
	one, rest := protocol.WildCardExactOne, protocol.WildCardZeroOrMore
	pattern := protocol.TopicFilter{{ScVal: topic}}
	if between {
		pattern = append(pattern, protocol.SegmentFilter{Wildcard: &one})
	}
	return append(pattern, protocol.SegmentFilter{ScVal: wallet}, protocol.SegmentFilter{Wildcard: &rest}), nil
}
