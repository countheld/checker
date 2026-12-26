// Package fakerpc is a stand-in Stellar RPC server for tests. It answers in the encoding the real one uses.
package fakerpc

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"

	"github.com/stellar/go-stellar-sdk/strkey"
	"github.com/stellar/go-stellar-sdk/xdr"
)

// NoTrustline is what a classic asset's contract says about an account that never agreed to hold the asset.
const NoTrustline = "HostError: Error(Contract, #13)\n\nEvent log (newest first):"

// Answer is what a contract function gives back: a value, or the error text of a refusal.
type Answer struct {
	Value xdr.ScVal
	Fail  string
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
	Time   int64

	mu       sync.Mutex
	requests int
}

// New starts a server that stops when the test ends.
func New(t *testing.T) *Server {
	s := &Server{Calls: map[string]Answer{}, Contracts: map[string]*xdr.ScMap{}, Classic: map[string]bool{}, Code: map[string]xdr.Hash{}, Time: 1_800_000_000}
	web := httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(web.Close)
	s.URL = web.URL
	return s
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
		} `json:"params"`
	}
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	var result map[string]any
	var err error
	switch request.Method {
	case "getLatestLedger":
		result = map[string]any{"sequence": ledger, "closeTime": strconv.FormatInt(s.Time, 10)}
	case "simulateTransaction":
		result, err = s.simulate(request.Params.Transaction)
	case "getLedgerEntries":
		result, err = s.entries(request.Params.Keys)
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

func (s *Server) entries(keys []string) (map[string]any, error) {
	found := []any{}
	for _, encoded := range keys {
		var key xdr.LedgerKey
		if err := xdr.SafeUnmarshalBase64(encoded, &key); err != nil {
			return nil, err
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
		found = append(found, map[string]any{"key": encoded, "xdr": data, "lastModifiedLedgerSeq": 1})
	}
	return map[string]any{"entries": found}, nil
}

// Contract returns the address of a made-up contract.
func Contract(n byte) string { return strkey.MustEncode(strkey.VersionByteContract, raw(n)) }

// Account returns the address of a made-up account.
func Account(n byte) string { return strkey.MustEncode(strkey.VersionByteAccountID, raw(n)) }

func raw(n byte) []byte {
	b := make([]byte, 32)
	b[0], b[31] = n, n
	return b
}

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
