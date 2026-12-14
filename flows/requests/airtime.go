package requests

import (
	"context"
	"encoding/json"

	"github.com/nyaruka/gocommon/urns"
	"github.com/nyaruka/goflow/core"
	"github.com/nyaruka/goflow/core/events"
	"github.com/nyaruka/goflow/flows"
	"github.com/shopspring/decimal"
)

func init() {
	registerType(TypeAirtimeCreate, func() flows.ServiceRequest { return &AirtimeCreate{} })
}

// TypeAirtimeCreate is the type of a request to create an airtime transfer
const TypeAirtimeCreate string = "airtime_create"

// AirtimeCreate is a request to create an airtime transfer. Its result is an *AirtimeCreateResult.
type AirtimeCreate struct {
	baseRequest

	TransferUUID events.EventUUID           `json:"transfer_uuid" validate:"required"`
	Sender       urns.URN                   `json:"sender,omitempty"`
	Recipient    urns.URN                   `json:"recipient"     validate:"required"`
	Amounts      map[string]decimal.Decimal `json:"amounts"`
}

// AirtimeCreateResult is the result of creating an airtime transfer
type AirtimeCreateResult struct {
	Transfer *core.AirtimeTransfer `json:"transfer"`
	HTTPLogs []*core.HTTPLog       `json:"http_logs,omitempty"`
}

// NewAirtimeCreate creates a new request to create an airtime transfer
func NewAirtimeCreate(transferUUID events.EventUUID, sender, recipient urns.URN, amounts map[string]decimal.Decimal) *AirtimeCreate {
	return &AirtimeCreate{
		baseRequest:  newBaseRequest(TypeAirtimeCreate),
		TransferUUID: transferUUID,
		Sender:       sender,
		Recipient:    recipient,
		Amounts:      amounts,
	}
}

// Do does this request with the airtime service
func (r *AirtimeCreate) Do(ctx context.Context, svcs flows.Services, sa flows.SessionAssets) (any, error) {
	svc, err := svcs.Airtime(sa)
	if err != nil {
		return nil, err
	}

	httpLogger := &core.HTTPLogger{}

	transfer, err := svc.Create(ctx, r.TransferUUID, r.Sender, r.Recipient, r.Amounts, httpLogger.Log)
	if err != nil {
		return nil, err
	}

	return &AirtimeCreateResult{Transfer: transfer, HTTPLogs: httpLogger.Logs}, nil
}

// ReadResult reads the result of a response to this request
func (r *AirtimeCreate) ReadResult(data json.RawMessage) (any, error) {
	return readResult[AirtimeCreateResult](data)
}
