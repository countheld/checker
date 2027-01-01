package chain

import (
	"fmt"
	"math/big"

	"github.com/stellar/go-stellar-sdk/strkey"
	"github.com/stellar/go-stellar-sdk/xdr"
)

// Number decodes a whole number of any size a contract can return.
func Number(v xdr.ScVal) (*big.Int, error) {
	wide := func(high *big.Int, low xdr.Uint64) *big.Int {
		return high.Add(high.Lsh(high, 64), new(big.Int).SetUint64(uint64(low)))
	}
	switch v.Type {
	case xdr.ScValTypeScvU32:
		return big.NewInt(int64(*v.U32)), nil
	case xdr.ScValTypeScvU64:
		return new(big.Int).SetUint64(uint64(*v.U64)), nil
	case xdr.ScValTypeScvU128:
		return wide(new(big.Int).SetUint64(uint64(v.U128.Hi)), v.U128.Lo), nil
	case xdr.ScValTypeScvI128:
		return wide(big.NewInt(int64(v.I128.Hi)), v.I128.Lo), nil
	}
	return nil, unexpected(v, "a number")
}

// Text decodes text.
func Text(v xdr.ScVal) (string, error) {
	switch v.Type {
	case xdr.ScValTypeScvString:
		return string(*v.Str), nil
	case xdr.ScValTypeScvSymbol:
		return string(*v.Sym), nil
	}
	return "", unexpected(v, "text")
}

// Bool decodes yes or no.
func Bool(v xdr.ScVal) (bool, error) {
	if v.Type != xdr.ScValTypeScvBool || v.B == nil {
		return false, unexpected(v, "yes or no")
	}
	return *v.B, nil
}

// Address decodes an address.
func Address(v xdr.ScVal) (string, error) {
	if v.Type != xdr.ScValTypeScvAddress {
		return "", unexpected(v, "an address")
	}
	return v.Address.String()
}

// Addresses decodes a list of addresses.
func Addresses(v xdr.ScVal) ([]string, error) {
	list, err := List(v)
	if err != nil {
		return nil, err
	}
	found := make([]string, len(list))
	for i, item := range list {
		if found[i], err = Address(item); err != nil {
			return nil, err
		}
	}
	return found, nil
}

// List decodes a list.
func List(v xdr.ScVal) ([]xdr.ScVal, error) {
	list, ok := v.GetVec()
	if !ok || list == nil {
		return nil, unexpected(v, "a list")
	}
	return *list, nil
}

// ByNumber decodes a map from small numbers to amounts.
func ByNumber(v xdr.ScVal) (map[uint32]*big.Int, error) {
	m, ok := v.GetMap()
	if !ok || m == nil {
		return nil, unexpected(v, "a map")
	}
	found := map[uint32]*big.Int{}
	for _, entry := range *m {
		key, ok := entry.Key.GetU32()
		if !ok {
			return nil, unexpected(entry.Key, "a small number")
		}
		amount, err := Number(entry.Val)
		if err != nil {
			return nil, err
		}
		found[uint32(key)] = amount
	}
	return found, nil
}

// Fields decodes a map with named fields.
func Fields(v xdr.ScVal) (Storage, error) {
	m, ok := v.GetMap()
	if !ok || m == nil {
		return nil, unexpected(v, "a map")
	}
	return byName(m), nil
}

func keys(v xdr.ScVal) ([]string, error) {
	m, ok := v.GetMap()
	if !ok || m == nil {
		return nil, unexpected(v, "a map")
	}
	found := make([]string, len(*m))
	for i, entry := range *m {
		var err error
		if found[i], err = Address(entry.Key); err != nil {
			return nil, err
		}
	}
	return found, nil
}

func unexpected(v xdr.ScVal, want string) error { return fmt.Errorf("got %s, want %s", v.Type, want) }

// AddressValue encodes a contract (C...) or an account (G...) for the network.
func AddressValue(s string) (xdr.ScVal, error) {
	version, raw, err := strkey.DecodeAny(s)
	if err != nil {
		return xdr.ScVal{}, fmt.Errorf("%q is not a Stellar address: %w", s, err)
	}
	var address xdr.ScAddress
	switch version {
	case strkey.VersionByteContract:
		id := xdr.ContractId(raw)
		address = xdr.ScAddress{Type: xdr.ScAddressTypeScAddressTypeContract, ContractId: &id}
	case strkey.VersionByteAccountID:
		id, err := xdr.AddressToAccountId(s)
		if err != nil {
			return xdr.ScVal{}, err
		}
		address = xdr.ScAddress{Type: xdr.ScAddressTypeScAddressTypeAccount, AccountId: &id}
	default:
		return xdr.ScVal{}, fmt.Errorf("%q is not a contract or an account", s)
	}
	return xdr.ScVal{Type: xdr.ScValTypeScvAddress, Address: &address}, nil
}
