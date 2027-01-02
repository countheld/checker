package report

import (
	"fmt"

	"github.com/stellar/go-stellar-sdk/strkey"
)

// The things that can be done to the money in a vault without asking the people who put it in.
const (
	StopWithdrawals   = "stop_withdrawals"
	SendOut           = "send_out"
	SetTotal          = "set_total"
	ReplaceCode       = "replace_code"
	MoveStrategies    = "move_between_strategies"
	ChooseTotalSetter = "choose_total_setter"
	ChoosePools       = "choose_pools"
	ChangeFee         = "change_fee"
)

// Power is one of those things, and who can do it.
type Power struct {
	Can string `json:"can"`
	// By is who has to sign. It is left out when the contract gives nobody a way to do it.
	By *Signer `json:"by,omitempty"`
	// Note says how it is done, or what limits it.
	Note string `json:"note,omitempty"`
	// Source is where to check that nobody can, when that was not read from the contract here.
	Source string `json:"source,omitempty"`
	// Approved is how much of the vault's own asset the signer has approved the vault to pay out, for a vault that
	// pays withdrawals from the signer's wallet.
	Approved *Amount `json:"approved,omitempty"`
}

// Signer is whose signature the network asks for.
type Signer struct {
	Address string `json:"address"`
	// Signatures is how many of the account's Keys it takes.
	Signatures int `json:"signatures"`
	Keys       int `json:"keys"`
	// Through is a contract the signature goes through, when the vault names that contract and not the account.
	Through string `json:"through,omitempty"`
}

// Contract says whether the signer is a contract, whose code we have not read, so who runs it is not shown.
func (s Signer) Contract() bool { return !strkey.IsValidEd25519PublicKey(s.Address) }

// Count writes how many signatures it takes.
func (s Signer) Count() string {
	switch {
	case s.Contract():
		return "a contract, and who runs it is not shown"
	case s.Signatures == 0:
		return "no set of its keys is enough"
	case s.Keys == 1:
		return "1 signature, the account's only key"
	case s.Signatures == 1:
		return fmt.Sprintf("1 signature, from any of %d keys", s.Keys)
	}
	return fmt.Sprintf("%d signatures, of %d keys", s.Signatures, s.Keys)
}
