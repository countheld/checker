// Package fakerpc is a stand-in Stellar RPC server for tests. It answers in the encoding the real one uses.
package fakerpc

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	protocol "github.com/stellar/go-stellar-sdk/protocols/rpc"
	"github.com/stellar/go-stellar-sdk/strkey"
	"github.com/stellar/go-stellar-sdk/xdr"
)

// NoTrustline is what a classic asset's contract says about an account that never agreed to hold the asset.
const NoTrustline = "HostError: Error(Contract, #13)\n\nEvent log (newest first):"

// NoAccount is what the network's own coin says about an account that does not exist.
const NoAccount = "HostError: Error(Contract, #6)\n\nEvent log (newest first):"

// Answer is what a contract function gives back: a value, or the error text of a refusal.
type Answer struct {
	Value xdr.ScVal
	Fail  string
}

// Event is something a contract announced, under a name.
type Event struct {
	Contract, Name string
	Ledger         uint32
	Value          xdr.ScVal
	Topics         []xdr.ScVal // what follows the name, such as who a token moved between
}

// filter is one question about events: from these contracts, or any, whose topics fit one of these patterns.
type filter struct {
	ContractIDs []string   `json:"contractIds"`
	Topics      [][]string `json:"topics"`
}

func (f filter) wants(contract string, topics []string) bool {
	fits := func(pattern []string) bool {
		for i, want := range pattern {
			if want == protocol.WildCardZeroOrMore {
				return true
			}
			if i >= len(topics) || (want != protocol.WildCardExactOne && want != topics[i]) {
				return false
			}
		}
		return len(pattern) == len(topics)
	}
	return (len(f.ContractIDs) == 0 || slices.Contains(f.ContractIDs, contract)) && slices.ContainsFunc(f.Topics, fits)
}

// Keys is who can sign for an account: its own key's weight, what a contract call asks for, and the other keys.
type Keys struct {
	Own, Needs byte
	Others     []int
}

// Server holds what the fake chain says. Set the fields before the first request.
type Server struct {
	URL string
	// Calls are the answers of contract functions, by "contract function" or, when the function takes an address,
	// "contract function address".
	Calls map[string]Answer
	// Contracts are the contracts that exist, with what they keep.
	Contracts map[string]*xdr.ScMap
	// Classic are the contracts of classic assets.
	Classic map[string]bool
	// Code is the hash of the code a contract runs. When left out, it is a made-up one.
	Code map[string]xdr.Hash
	// Ledger gives the ledger of each answer, counting requests from 1. When nil, it is always 100.
	Ledger func(request int) uint32
	Time   int64 // when the latest ledger closed; each earlier one closed LedgerSeconds before the next
	// Written is the ledger a contract was last written in. When left out, it is 1.
	Written map[string]uint32
	// LiveUntil is the last ledger a contract's rent is paid up to. When left out, it is far off.
	LiveUntil map[string]uint32
	// Events are what contracts announced, oldest first.
	Events []Event
	// Oldest is the first ledger the server still keeps.
	Oldest uint32
	// Window is how many ledgers one request for events looks through. Zero means all of them.
	Window uint32
	// Broken, when set, may answer a request badly in the server's place, and says whether it did. It is given the
	// request's number, counting from 1, and the number a reply has to carry to be taken as the answer to it.
	Broken func(w http.ResponseWriter, request int, id string) bool
	// Accounts are the accounts that exist, with who can sign for them.
	Accounts map[string]Keys
	// Since is how many more ledgers have closed by the time events are asked for.
	Since uint32

	mu       sync.Mutex
	requests int
}

// Break starts counting requests again and lets broken answer them from now on.
func (s *Server) Break(broken func(w http.ResponseWriter, request int, id string) bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests, s.Broken = 0, broken
}

// LedgerSeconds is how long the fake chain takes to close a ledger.
const LedgerSeconds = 5

// New starts a server that stops when the test ends.
func New(t *testing.T) *Server {
	s := &Server{Calls: map[string]Answer{}, Contracts: map[string]*xdr.ScMap{}, Classic: map[string]bool{}, Code: map[string]xdr.Hash{}, Written: map[string]uint32{}, LiveUntil: map[string]uint32{}, Accounts: map[string]Keys{}, Oldest: 1, Time: 1_800_000_000}
	web := httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(web.Close)
	s.URL = web.URL
	return s
}

// ClosedAt is when a ledger closed, while the latest one is 100.
func (s *Server) ClosedAt(ledger uint32) time.Time {
	return time.Unix(s.Time-(100-int64(ledger))*LedgerSeconds, 0).UTC()
}

// Requests is how many questions the server got.
func (s *Server) Requests() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.requests
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests++
	ledger := uint32(100)
	if s.Ledger != nil {
		ledger = s.Ledger(s.requests)
	}
	var request struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
		Params struct {
			Transaction string   `json:"transaction"`
			Keys        []string `json:"keys"`
			StartLedger uint32   `json:"startLedger"`
			Filters     []filter `json:"filters"`
			Pagination  struct {
				Cursor string `json:"cursor"`
				Limit  int    `json:"limit"`
			} `json:"pagination"`
		} `json:"params"`
	}
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if s.Broken != nil && s.Broken(w, s.requests, string(request.ID)) {
		return
	}
	var result map[string]any
	var err error
	switch request.Method {
	case "simulateTransaction":
		result, err = s.simulate(request.Params.Transaction)
	case "getLedgerEntries":
		result, err = s.entries(request.Params.Keys)
	case "getHealth":
		result = map[string]any{"status": "healthy", "oldestLedger": s.Oldest,
			"oldestLedgerCloseTime": strconv.FormatInt(s.ClosedAt(s.Oldest).Unix(), 10)}
	case "getLedgers":
		start := request.Params.StartLedger
		if start < s.Oldest || start > ledger {
			err = fmt.Errorf("ledger %d is not kept", start)
			break
		}
		result = map[string]any{"ledgers": []any{map[string]any{
			"sequence": start, "ledgerCloseTime": strconv.FormatInt(s.ClosedAt(start).Unix(), 10),
		}}}
	case "getEvents":
		p := request.Params
		tooMany := func(f filter) bool { return len(f.Topics) > protocol.MaxTopicsLimit }
		if len(p.Filters) == 0 || len(p.Filters) > protocol.MaxFiltersLimit || slices.ContainsFunc(p.Filters, tooMany) {
			err = fmt.Errorf("a server does not take that many questions at once, or none")
			break
		}
		result, err = s.events(p.Filters, p.StartLedger, p.Pagination.Cursor, p.Pagination.Limit, ledger+s.Since)
	default:
		err = fmt.Errorf("the checker must only read, and asked for %q", request.Method)
	}
	reply := map[string]any{"jsonrpc": "2.0", "id": request.ID}
	if err != nil {
		reply["error"] = map[string]any{"code": -32000, "message": err.Error()}
	} else {
		result["latestLedger"] = ledger
		reply["result"] = result
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(reply)
}

func (s *Server) simulate(envelope string) (map[string]any, error) {
	var tx xdr.TransactionEnvelope
	if err := xdr.SafeUnmarshalBase64(envelope, &tx); err != nil {
		return nil, err
	}
	call := tx.Operations()[0].Body.MustInvokeHostFunctionOp().HostFunction.MustInvokeContract()
	contract, err := call.ContractAddress.String()
	if err != nil {
		return nil, err
	}
	key := contract + " " + string(call.FunctionName)
	for _, arg := range call.Args {
		if list, ok := arg.GetVec(); ok && list != nil && len(*list) > 0 { // a named choice, such as which asset
			arg = (*list)[len(*list)-1]
		}
		address, err := arg.MustAddress().String()
		if err != nil {
			return nil, err
		}
		key += " " + address
	}
	answer, ok := s.Calls[key]
	if !ok {
		return nil, fmt.Errorf("the fake chain has no answer for %s", key)
	}
	if answer.Fail != "" {
		return map[string]any{"error": answer.Fail}, nil
	}
	encoded, err := xdr.MarshalBase64(answer.Value)
	if err != nil {
		return nil, err
	}
	return map[string]any{"results": []any{map[string]any{"xdr": encoded, "auth": []string{}}}}, nil
}

// events answers one page: those from start, or after the cursor, looking through at most Window ledgers.
func (s *Server) events(filters []filter, start uint32, cursor string, limit int, latest uint32) (map[string]any, error) {
	after := -1 // the index of the last event already given
	if cursor != "" {
		from, err := protocol.ParseCursor(cursor)
		if err != nil {
			return nil, err
		}
		start, after = from.Ledger, int(from.Event)-1
	}
	if start < s.Oldest || start > latest {
		return nil, fmt.Errorf("ledger %d is not kept", start)
	}
	end := latest
	if s.Window > 0 {
		end = min(end, start+s.Window)
	}
	found := []any{}
	reached := protocol.Cursor{Ledger: end}
	for i, e := range s.Events {
		if i <= after || e.Ledger < start || e.Ledger > end {
			continue
		}
		var topics []string
		for _, v := range append([]xdr.ScVal{Symbol(e.Name)}, e.Topics...) {
			topic, err := xdr.MarshalBase64(v)
			if err != nil {
				return nil, err
			}
			topics = append(topics, topic)
		}
		if !slices.ContainsFunc(filters, func(f filter) bool { return f.wants(e.Contract, topics) }) {
			continue
		}
		value, err := xdr.MarshalBase64(e.Value)
		if err != nil {
			return nil, err
		}
		found = append(found, map[string]any{
			"type": "contract", "ledger": e.Ledger, "contractId": e.Contract,
			"ledgerClosedAt": s.ClosedAt(e.Ledger).Format(time.RFC3339), "topic": topics, "value": value,
		})
		if len(found) == limit {
			// The event number in the cursor holds how far the list was read.
			reached = protocol.Cursor{Ledger: e.Ledger, Event: uint32(i + 1)}
			break
		}
	}
	return map[string]any{"events": found, "cursor": reached.String()}, nil
}

func (s *Server) entries(keys []string) (map[string]any, error) {
	found := []any{}
	for _, encoded := range keys {
		var key xdr.LedgerKey
		if err := xdr.SafeUnmarshalBase64(encoded, &key); err != nil {
			return nil, err
		}
		if key.Type == xdr.LedgerEntryTypeAccount {
			entry, err := s.account(key.MustAccount().AccountId)
			if err != nil {
				return nil, err
			}
			if entry != "" {
				found = append(found, map[string]any{"key": encoded, "xdr": entry, "lastModifiedLedgerSeq": 1})
			}
			continue
		}
		id := key.MustContractData().Contract
		contract, err := id.String()
		if err != nil {
			return nil, err
		}
		storage, ok := s.Contracts[contract]
		if !ok {
			continue
		}
		instance := xdr.ScContractInstance{Storage: storage}
		if s.Classic[contract] {
			instance.Executable.Type = xdr.ContractExecutableTypeContractExecutableStellarAsset
		} else {
			code, ok := s.Code[contract]
			if !ok {
				code = xdr.Hash{1}
			}
			instance.Executable = xdr.ContractExecutable{
				Type: xdr.ContractExecutableTypeContractExecutableWasm, WasmHash: &code,
			}
		}
		data, err := xdr.MarshalBase64(xdr.LedgerEntryData{
			Type: xdr.LedgerEntryTypeContractData,
			ContractData: &xdr.ContractDataEntry{
				Contract:   id,
				Key:        xdr.ScVal{Type: xdr.ScValTypeScvLedgerKeyContractInstance},
				Durability: xdr.ContractDataDurabilityPersistent,
				Val:        xdr.ScVal{Type: xdr.ScValTypeScvContractInstance, Instance: &instance},
			},
		})
		if err != nil {
			return nil, err
		}
		written, ok := s.Written[contract]
		if !ok {
			written = 1
		}
		until, ok := s.LiveUntil[contract]
		if !ok {
			until = 1_000_000
		}
		found = append(found, map[string]any{"key": encoded, "xdr": data, "lastModifiedLedgerSeq": written, "liveUntilLedgerSeq": until})
	}
	return map[string]any{"entries": found}, nil
}

// account is the ledger entry of an account, or nothing when there is none.
func (s *Server) account(id xdr.AccountId) (string, error) {
	a, ok := s.Accounts[id.Address()]
	if !ok {
		return "", nil
	}
	entry := xdr.AccountEntry{AccountId: id, Thresholds: xdr.Thresholds{a.Own, 0, a.Needs, 0}}
	for i, weight := range a.Others {
		other := xdr.Uint256{byte(i + 1)}
		entry.Signers = append(entry.Signers, xdr.Signer{
			Key:    xdr.SignerKey{Type: xdr.SignerKeyTypeSignerKeyTypeEd25519, Ed25519: &other},
			Weight: xdr.Uint32(weight),
		})
	}
	return xdr.MarshalBase64(xdr.LedgerEntryData{Type: xdr.LedgerEntryTypeAccount, Account: &entry})
}

// Bool is yes or no.
func Bool(b bool) xdr.ScVal { return xdr.ScVal{Type: xdr.ScValTypeScvBool, B: &b} }

// Contract returns the address of a made-up contract.
func Contract(n byte) string { return strkey.MustEncode(strkey.VersionByteContract, raw(n)) }

// Account returns the address of a made-up account.
func Account(n byte) string { return strkey.MustEncode(strkey.VersionByteAccountID, raw(n)) }

func raw(n byte) []byte {
	b := make([]byte, 32)
	b[0], b[31] = n, n
	return b
}

// Void is the answer that there is nothing.
func Void() xdr.ScVal { return xdr.ScVal{Type: xdr.ScValTypeScvVoid} }

// Number is a contract's usual whole number, an i128.
func Number(n int64) xdr.ScVal {
	high := xdr.Int64(0)
	if n < 0 {
		high = -1
	}
	return xdr.ScVal{Type: xdr.ScValTypeScvI128, I128: &xdr.Int128Parts{Hi: high, Lo: xdr.Uint64(n)}}
}

// U32 is a small whole number.
func U32(n uint32) xdr.ScVal {
	v := xdr.Uint32(n)
	return xdr.ScVal{Type: xdr.ScValTypeScvU32, U32: &v}
}

// U64 is a whole number, as contracts keep moments.
func U64(n uint64) xdr.ScVal {
	v := xdr.Uint64(n)
	return xdr.ScVal{Type: xdr.ScValTypeScvU64, U64: &v}
}

// Text is text.
func Text(s string) xdr.ScVal {
	v := xdr.ScString(s)
	return xdr.ScVal{Type: xdr.ScValTypeScvString, Str: &v}
}

// Symbol is a name.
func Symbol(s string) xdr.ScVal {
	v := xdr.ScSymbol(s)
	return xdr.ScVal{Type: xdr.ScValTypeScvSymbol, Sym: &v}
}

// Address is an address.
func Address(s string) xdr.ScVal {
	version, id, err := strkey.DecodeAny(s)
	if err != nil {
		panic(err)
	}
	if version == strkey.VersionByteContract {
		contract := xdr.ContractId(id)
		return xdr.ScVal{Type: xdr.ScValTypeScvAddress, Address: &xdr.ScAddress{
			Type: xdr.ScAddressTypeScAddressTypeContract, ContractId: &contract,
		}}
	}
	account := xdr.MustAddress(s)
	return xdr.ScVal{Type: xdr.ScValTypeScvAddress, Address: &xdr.ScAddress{
		Type: xdr.ScAddressTypeScAddressTypeAccount, AccountId: &account,
	}}
}

// List is a list.
func List(items ...xdr.ScVal) xdr.ScVal {
	v := xdr.ScVec(items)
	p := &v
	return xdr.ScVal{Type: xdr.ScValTypeScvVec, Vec: &p}
}

// Pairs makes what a contract keeps, from keys and values in turn.
func Pairs(items ...xdr.ScVal) *xdr.ScMap {
	m := xdr.ScMap{}
	for i := 0; i < len(items); i += 2 {
		m = append(m, xdr.ScMapEntry{Key: items[i], Val: items[i+1]})
	}
	return &m
}

// Map is a map value.
func Map(items ...xdr.ScVal) xdr.ScVal {
	m := Pairs(items...)
	return xdr.ScVal{Type: xdr.ScValTypeScvMap, Map: &m}
}
