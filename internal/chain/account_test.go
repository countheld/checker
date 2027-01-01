package chain

import (
	"testing"

	"github.com/stellar/go-stellar-sdk/xdr"
)

func TestHowManyKeysItTakes(t *testing.T) {
	key := func(weight int) xdr.Signer {
		return xdr.Signer{Key: xdr.SignerKey{Type: xdr.SignerKeyTypeSignerKeyTypeEd25519, Ed25519: &xdr.Uint256{}}, Weight: xdr.Uint32(weight)}
	}
	secret := xdr.Signer{Key: xdr.SignerKey{Type: xdr.SignerKeyTypeSignerKeyTypeHashX, HashX: &xdr.Uint256{}}, Weight: 9}
	for name, test := range map[string]struct {
		own, needs byte
		others     []xdr.Signer
		want       Keys
	}{
		"a new account":                 {1, 0, nil, Keys{Needed: 1, Held: 1}},
		"two of three":                  {1, 2, []xdr.Signer{key(1), key(1)}, Keys{Needed: 2, Held: 3}},
		"its own key counts for little": {1, 20, []xdr.Signer{key(10), key(10), key(10)}, Keys{Needed: 2, Held: 4}},
		"one key is enough on its own":  {0, 2, []xdr.Signer{key(1), key(5)}, Keys{Needed: 1, Held: 2}},
		"nothing is enough":             {1, 9, []xdr.Signer{key(1)}, Keys{Needed: 0, Held: 2}},
		"its own key is switched off":   {0, 0, nil, Keys{}},
		"a secret's hash cannot sign":   {1, 0, []xdr.Signer{secret}, Keys{Needed: 1, Held: 1}},
	} {
		got := signing(xdr.AccountEntry{Thresholds: xdr.Thresholds{test.own, 0, test.needs, 0}, Signers: test.others})
		if got != test.want {
			t.Errorf("%s: got %+v, want %+v", name, got, test.want)
		}
	}
}
