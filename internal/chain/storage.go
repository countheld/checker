package chain

import (
	"context"
	"fmt"
	"math/big"
	"strconv"
	"strings"
	"time"

	protocol "github.com/stellar/go-stellar-sdk/protocols/rpc"
	"github.com/stellar/go-stellar-sdk/xdr"
)

// Storage is what a contract keeps under names, such as "Treasury". Values kept under any other kind of key are
// left out.
type Storage map[string]xdr.ScVal

// Has says whether the contract keeps something under name.
func (s Storage) Has(name string) bool {
	_, ok := s[name]
	return ok
}

// Number returns the whole number kept under name.
func (s Storage) Number(name string) (*big.Int, error) { return kept(s, name, Number) }

// Bool returns the yes or no kept under name.
func (s Storage) Bool(name string) (bool, error) { return kept(s, name, Bool) }

// Address returns the address kept under name.
func (s Storage) Address(name string) (string, error) { return kept(s, name, Address) }

// Time returns the moment kept under name, in seconds since 1970.
func (s Storage) Time(name string) (time.Time, error) {
	n, err := s.Number(name)
	if err != nil {
		return time.Time{}, err
	}
	if !n.IsInt64() {
		return time.Time{}, fmt.Errorf("%s: %s is not a moment", name, n)
	}
	return time.Unix(n.Int64(), 0).UTC(), nil
}

// Fields returns the map kept under name, by the names of its fields.
func (s Storage) Fields(name string) (Storage, error) { return kept(s, name, Fields) }

// ByNumber returns the map from small numbers to amounts kept under name.
func (s Storage) ByNumber(name string) (map[uint32]*big.Int, error) { return kept(s, name, ByNumber) }

// List returns the list kept under name.
func (s Storage) List(name string) ([]xdr.ScVal, error) { return kept(s, name, List) }

// Keys returns the addresses that the map kept under name has as its keys.
func (s Storage) Keys(name string) ([]string, error) { return kept(s, name, keys) }

func kept[T any](s Storage, name string, decode func(xdr.ScVal) (T, error)) (T, error) {
	var none T
	v, ok := s[name]
	if !ok {
		return none, fmt.Errorf("the contract keeps nothing under %s", name)
	}
	decoded, err := decode(v)
	if err != nil {
		return none, fmt.Errorf("%s: %w", name, err)
	}
	return decoded, nil
}

// Storage reads what each contract keeps.
func (c *Client) Storage(into *map[string]Storage, contracts ...string) Read {
	return func(ctx context.Context) (Seen, error) {
		instances, ledger, err := c.instances(ctx, contracts)
		if err != nil {
			return Seen{}, err
		}
		found := map[string]Storage{}
		var raw strings.Builder // what two rounds are compared by, so a change is noticed
		for _, contract := range contracts {
			instance := instances[contract]
			found[contract] = byName(instance.Storage)
			encoded, err := xdr.MarshalBase64(instance)
			if err != nil {
				return Seen{}, fmt.Errorf("reading what %s keeps: %w", contract, err)
			}
			raw.WriteString(encoded + " ")
		}
		*into = found
		return Seen{Ledger: ledger, Raw: raw.String()}, nil
	}
}

// Running is what a contract's main entry says about how it stands.
type Running struct {
	Code     string // the code it runs, by its hash
	Archived bool   // its rent ran out and the network put it away, until someone restores it
}

// Running reads the code a contract runs and whether it has been archived, both from its one main entry.
func (c *Client) Running(into *Running, contract string) Read {
	return func(ctx context.Context) (Seen, error) {
		instances, ledger, err := c.instances(ctx, []string{contract})
		if err != nil {
			return Seen{}, err
		}
		found := instances[contract]
		if found.liveUntil == nil {
			return Seen{}, fmt.Errorf("the RPC server did not say how long %s is kept for", contract)
		}
		*into = Running{Archived: *found.liveUntil < ledger}
		if hash := found.Executable.WasmHash; hash != nil {
			into.Code = hash.HexString()
		}
		return Seen{Ledger: ledger, Raw: into.Code + " " + strconv.FormatBool(into.Archived)}, nil
	}
}

// Code reads which code each contract runs, by its hash. A classic asset runs no code of its own and has "".
func (c *Client) Code(into *map[string]string, contracts ...string) Read {
	return func(ctx context.Context) (Seen, error) {
		instances, ledger, err := c.instances(ctx, contracts)
		if err != nil {
			return Seen{}, err
		}
		found := map[string]string{}
		var raw strings.Builder
		for _, contract := range contracts {
			found[contract] = ""
			if hash := instances[contract].Executable.WasmHash; hash != nil {
				found[contract] = hash.HexString()
			}
			raw.WriteString(found[contract] + " ")
		}
		*into = found
		return Seen{Ledger: ledger, Raw: raw.String()}, nil
	}
}

// instance is a contract's main entry, and the last ledger its rent is paid up to.
type instance struct {
	xdr.ScContractInstance
	liveUntil *uint32
}

// instances reads the main entry of each contract. All of them come from one ledger.
func (c *Client) instances(ctx context.Context, contracts []string) (map[string]instance, uint32, error) {
	keys := make([]string, len(contracts))
	for i, contract := range contracts {
		key, err := instanceKey(contract)
		if err != nil {
			return nil, 0, err
		}
		keys[i] = key
	}
	resp, err := c.rpc.GetLedgerEntries(ctx, protocol.GetLedgerEntriesRequest{Keys: keys})
	if err != nil {
		return nil, 0, fmt.Errorf("asking the RPC server for contracts: %w", err)
	}
	found := map[string]instance{}
	for _, entry := range resp.Entries {
		var data xdr.LedgerEntryData
		if err := xdr.SafeUnmarshalBase64(entry.DataXDR, &data); err != nil {
			return nil, 0, fmt.Errorf("reading a contract: %w", err)
		}
		contract, ok := data.GetContractData()
		if !ok || contract.Val.Instance == nil {
			return nil, 0, fmt.Errorf("asked for a contract and got %s", data.Type)
		}
		address, err := contract.Contract.String()
		if err != nil {
			return nil, 0, err
		}
		found[address] = instance{*contract.Val.Instance, entry.LiveUntilLedgerSeq}
	}
	for _, contract := range contracts {
		if _, ok := found[contract]; !ok {
			return nil, 0, fmt.Errorf("contract %s was not found", contract)
		}
	}
	return found, resp.LatestLedger, nil
}

// instanceKey is the name of a contract's main entry in the ledger.
func instanceKey(contract string) (string, error) {
	address, err := AddressValue(contract)
	if err != nil {
		return "", err
	}
	return xdr.MarshalBase64(xdr.LedgerKey{
		Type: xdr.LedgerEntryTypeContractData,
		ContractData: &xdr.LedgerKeyContractData{
			Contract:   *address.Address,
			Key:        xdr.ScVal{Type: xdr.ScValTypeScvLedgerKeyContractInstance},
			Durability: xdr.ContractDataDurabilityPersistent,
		},
	})
}

// byName keeps the entries whose key is a name: either a symbol, or a list holding only a symbol.
func byName(m *xdr.ScMap) Storage {
	named := Storage{}
	if m == nil {
		return named
	}
	for _, entry := range *m {
		key := entry.Key
		if list, ok := key.GetVec(); ok && list != nil && len(*list) == 1 {
			key = (*list)[0]
		}
		if name, ok := key.GetSym(); ok {
			named[string(name)] = entry.Val
		}
	}
	return named
}
