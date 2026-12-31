package chain

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	protocol "github.com/stellar/go-stellar-sdk/protocols/rpc"
	"github.com/stellar/go-stellar-sdk/xdr"
)

// An RPC server keeps only some days of ledgers and events, and drops the oldest as new ones close.
const (
	margin     = 20               // the oldest ledgers we leave alone, so that none is dropped between two requests
	slowest    = 10 * time.Second // no ledger takes longer than this to close
	eventPage  = 100
	eventPages = 100 // far more than the pages a server's history needs
)

// Event is something a contract announced.
type Event struct {
	Ledger uint32
	At     time.Time
	Value  xdr.ScVal
}

// Written reads the ledger in which a contract's main entry was last written. Nothing the contract keeps there has
// changed since.
func (c *Client) Written(into *uint32, contract string) Read {
	return func(ctx context.Context) (Seen, error) {
		key, err := instanceKey(contract)
		if err != nil {
			return Seen{}, err
		}
		resp, err := c.rpc.GetLedgerEntries(ctx, protocol.GetLedgerEntriesRequest{Keys: []string{key}})
		if err != nil {
			return Seen{}, fmt.Errorf("asking the RPC server when %s was last written: %w", contract, err)
		}
		if len(resp.Entries) != 1 || resp.Entries[0].LastModifiedLedger == 0 {
			return Seen{}, fmt.Errorf("the RPC server did not say when %s was last written", contract)
		}
		*into = resp.Entries[0].LastModifiedLedger
		return Seen{Ledger: resp.LatestLedger, Raw: strconv.FormatUint(uint64(*into), 10)}, nil
	}
}

// ClosedBy returns a moment by which a ledger had closed: the moment it closed, or, for a ledger older than the server
// keeps, a later one.
func (c *Client) ClosedBy(ctx context.Context, ledger uint32) (time.Time, error) {
	start, startClosedBy, err := c.kept(ctx)
	if err != nil {
		return time.Time{}, err
	}
	if ledger < start {
		return startClosedBy, nil
	}
	// A public server is several machines, and the one asked now may be a little behind the one that was asked before.
	for try := 1; ; try++ {
		at, err := c.closed(ctx, ledger)
		if err == nil || try == maxTries {
			return at, err
		}
		select {
		case <-ctx.Done():
			return time.Time{}, ctx.Err()
		case <-time.After(c.pause):
		}
	}
}

// closed asks when one ledger closed.
func (c *Client) closed(ctx context.Context, ledger uint32) (time.Time, error) {
	resp, err := c.rpc.GetLedgers(ctx, protocol.GetLedgersRequest{
		StartLedger: ledger, Pagination: &protocol.LedgerPaginationOptions{Limit: 1},
	})
	if err != nil {
		return time.Time{}, fmt.Errorf("asking for ledger %d: %w", ledger, err)
	}
	if len(resp.Ledgers) != 1 || resp.Ledgers[0].Sequence != ledger || resp.Ledgers[0].LedgerCloseTime <= 0 {
		return time.Time{}, fmt.Errorf("the RPC server did not give ledger %d", ledger)
	}
	return time.Unix(resp.Ledgers[0].LedgerCloseTime, 0).UTC(), nil
}

// LastEvent returns the newest event called name that a contract announced up to ledger upTo, or nil when there is
// none among those the server still keeps. In that case there was none from since until upTo.
func (c *Client) LastEvent(ctx context.Context, contract, name string, upTo uint32) (last *Event, since time.Time, err error) {
	start, since, err := c.kept(ctx)
	if err != nil {
		return nil, time.Time{}, err
	}
	if upTo < start {
		return nil, time.Time{}, fmt.Errorf("the RPC server keeps no events up to ledger %d", upTo)
	}
	request, err := eventsNamed(contract, name, start)
	if err != nil {
		return nil, time.Time{}, err
	}
	err = c.eachEvent(ctx, request, upTo, func(e protocol.EventInfo) (err error) {
		last, err = decodeEvent(e)
		return err
	})
	if err != nil {
		return nil, time.Time{}, fmt.Errorf("the events of %s: %w", contract, err)
	}
	return last, since, nil
}

// eachEvent hands take every event the request matches, oldest first, up to ledger upTo.
func (c *Client) eachEvent(ctx context.Context, request protocol.GetEventsRequest, upTo uint32, take func(protocol.EventInfo) error) error {
	var before protocol.Cursor
	for range eventPages {
		resp, err := c.rpc.GetEvents(ctx, request)
		if err != nil {
			return fmt.Errorf("asking for them: %w", err)
		}
		for _, e := range resp.Events {
			if e.Ledger < 0 || uint32(e.Ledger) > upTo {
				continue
			}
			if err := take(e); err != nil {
				return err
			}
		}
		cursor, err := protocol.ParseCursor(resp.Cursor)
		if err != nil {
			return err
		}
		// A full page may have stopped part way through a ledger.
		if cursor.Ledger > upTo || (cursor.Ledger == upTo && len(resp.Events) < eventPage) {
			return nil
		}
		if cursor == before { // the server has not seen that far yet
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(c.pause):
			}
		}
		before = cursor
		request.StartLedger, request.Pagination.Cursor = 0, &cursor
	}
	return fmt.Errorf("they did not reach ledger %d", upTo)
}

// kept returns the first ledger we ask about, and a moment by which it had closed.
func (c *Client) kept(ctx context.Context) (uint32, time.Time, error) {
	health, err := c.rpc.GetHealth(ctx)
	if err != nil {
		return 0, time.Time{}, fmt.Errorf("asking how far back the RPC server goes: %w", err)
	}
	if health.OldestLedger == 0 || health.OldestLedgerCloseTime <= 0 {
		return 0, time.Time{}, errors.New("the RPC server did not say how far back it goes")
	}
	closedBy := time.Unix(health.OldestLedgerCloseTime, 0).Add(margin * slowest).UTC()
	return health.OldestLedger + margin, closedBy, nil
}

// eventsNamed asks for a contract's events whose first topic is name, from ledger start.
func eventsNamed(contract, name string, start uint32) (protocol.GetEventsRequest, error) {
	symbol := xdr.ScSymbol(name)
	topic, err := xdr.ScVal{Type: xdr.ScValTypeScvSymbol, Sym: &symbol}.MarshalBinary()
	if err != nil {
		return protocol.GetEventsRequest{}, err
	}
	rest := protocol.WildCardZeroOrMore
	return protocol.GetEventsRequest{
		StartLedger: start,
		Filters: []protocol.EventFilter{{
			ContractIDs: []string{contract},
			Topics:      []protocol.TopicFilter{{{ScVal: topic}, {Wildcard: &rest}}},
		}},
		Pagination: &protocol.PaginationOptions{Limit: eventPage},
	}, nil
}

func decodeEvent(e protocol.EventInfo) (*Event, error) {
	at, err := time.Parse(time.RFC3339, e.LedgerClosedAt)
	if err != nil {
		return nil, err
	}
	var value xdr.ScVal
	if err := xdr.SafeUnmarshalBase64(e.ValueXDR, &value); err != nil {
		return nil, err
	}
	return &Event{Ledger: uint32(e.Ledger), At: at.UTC(), Value: value}, nil
}
