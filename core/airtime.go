package core

import (
	"github.com/nyaruka/gocommon/urns"
	"github.com/shopspring/decimal"
)

// AirtimeTransfer is the result of an attempted airtime transfer
type AirtimeTransfer struct {
	ExternalID string          `json:"external_id,omitempty"` // provider transaction id, when known after initiation
	Sender     urns.URN        `json:"sender,omitempty"`
	Recipient  urns.URN        `json:"recipient"`
	Currency   string          `json:"currency"`
	Amount     decimal.Decimal `json:"amount"`
}
