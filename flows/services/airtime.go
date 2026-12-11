package services

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/nyaruka/gocommon/jsonx"
	"github.com/nyaruka/gocommon/urns"
	"github.com/nyaruka/goflow/core"
	"github.com/nyaruka/goflow/core/events"
	"github.com/nyaruka/goflow/flows"
	"github.com/shopspring/decimal"
)

// Airtime is the service of requests done by the engine's airtime service
const Airtime = "airtime"

// FunctionAirtimeCreate is the function of requests which create an airtime transfer
const FunctionAirtimeCreate = "create"

// AirtimeCreateParams are the params of a request to create an airtime transfer
type AirtimeCreateParams struct {
	TransferUUID events.EventUUID           `json:"transfer_uuid"`
	Sender       urns.URN                   `json:"sender,omitempty"`
	Recipient    urns.URN                   `json:"recipient"`
	Amounts      map[string]decimal.Decimal `json:"amounts"`
}

// AirtimeCreateResult is the result of a request to create an airtime transfer
type AirtimeCreateResult struct {
	ExternalID string          `json:"external_id,omitempty"`
	Sender     urns.URN        `json:"sender,omitempty"`
	Recipient  urns.URN        `json:"recipient"`
	Currency   string          `json:"currency"`
	Amount     decimal.Decimal `json:"amount"`
	HTTPLogs   []*core.HTTPLog `json:"http_logs,omitempty"`
}

// Transfer returns the transfer this result describes
func (r *AirtimeCreateResult) Transfer() *core.AirtimeTransfer {
	return &core.AirtimeTransfer{ExternalID: r.ExternalID, Sender: r.Sender, Recipient: r.Recipient, Currency: r.Currency, Amount: r.Amount}
}

// NewAirtimeCreate creates a request to create an airtime transfer
func NewAirtimeCreate(transferUUID events.EventUUID, sender, recipient urns.URN, amounts map[string]decimal.Decimal) *flows.ServiceRequest {
	params := &AirtimeCreateParams{TransferUUID: transferUUID, Sender: sender, Recipient: recipient, Amounts: amounts}

	return &flows.ServiceRequest{Service: Airtime, Function: FunctionAirtimeCreate, Params: jsonx.MustMarshal(params)}
}

// ReadAirtimeCreate reads the params of a request to create an airtime transfer and the result of its response
func ReadAirtimeCreate(request *flows.ServiceRequest, response *flows.ServiceResponse) (*AirtimeCreateParams, *AirtimeCreateResult, error) {
	p, err := readParams(request.Params, &AirtimeCreateParams{})
	if err != nil {
		return nil, nil, err
	}
	r, err := readResult(response, &AirtimeCreateResult{})
	if err != nil {
		return nil, nil, err
	}
	return p, r, nil
}

// NewAirtimeClient returns a client which does airtime requests with the given airtime service
func NewAirtimeClient(svc flows.AirtimeService) flows.ServiceClient {
	return &airtimeClient{svc: svc}
}

type airtimeClient struct {
	svc flows.AirtimeService
}

func (c *airtimeClient) Do(ctx context.Context, function string, params json.RawMessage) (json.RawMessage, error) {
	switch function {
	case FunctionAirtimeCreate:
		p, err := readParams(params, &AirtimeCreateParams{})
		if err != nil {
			return nil, err
		}

		httpLogger := &core.HTTPLogger{}

		t, err := c.svc.Create(ctx, p.TransferUUID, p.Sender, p.Recipient, p.Amounts, httpLogger.Log)
		if err != nil {
			return nil, err
		}

		return jsonx.Marshal(&AirtimeCreateResult{
			ExternalID: t.ExternalID,
			Sender:     t.Sender,
			Recipient:  t.Recipient,
			Currency:   t.Currency,
			Amount:     t.Amount,
			HTTPLogs:   httpLogger.Logs,
		})
	}

	return nil, fmt.Errorf("no such function %s", function)
}
