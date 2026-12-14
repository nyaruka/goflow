package actions

import (
	"context"
	"fmt"

	"github.com/nyaruka/gocommon/urns"
	"github.com/nyaruka/goflow/assets"
	"github.com/nyaruka/goflow/core/events"
	"github.com/nyaruka/goflow/excellent/types"
	"github.com/nyaruka/goflow/flows"
	"github.com/nyaruka/goflow/flows/services"
	"github.com/shopspring/decimal"
)

func init() {
	registerType(TypeTransferAirtime, func() flows.Action { return &TransferAirtime{} })
}

const (
	// TypeTransferAirtime is the type for the transfer airtime action
	TypeTransferAirtime string = "transfer_airtime"

	TransferAirtimeOutputLocal = "_new_transfer"
)

// maximum allowed value for a single amount - generous enough for even hyperinflated currencies
var maxAirtimeAmount = decimal.New(1, 15) // 1,000,000,000,000,000

// TransferAirtime attempts to make an airtime transfer to the contact, using their first phone URN
// as the recipient.
//
// An [event:airtime_created] event will be created if the airtime transfer could be initiated.
// The action sets a `_new_transfer` local to the UUID of that event when the transfer is initiated,
// and to an empty string otherwise.
//
//	{
//	  "uuid": "8eebd020-1af5-431c-b943-aa670fc74da9",
//	  "type": "transfer_airtime",
//	  "amounts": {"RWF": 500, "USD": 0.5}
//	}
//
// @action transfer_airtime
type TransferAirtime struct {
	baseAction
	onlineAction

	Amounts map[string]decimal.Decimal `json:"amounts" validate:"required,max=100,dive,keys,max=8,endkeys"`
}

// Validate validates our action is valid
func (a *TransferAirtime) Validate() error {
	// bound each amount - an untrusted definition could otherwise carry a decimal like
	// 1E999999999 which is cheap to parse but expensive to do arithmetic with. The general
	// range check comes first because comparing against such an extreme exponent is itself
	// expensive.
	for currency, amount := range a.Amounts {
		if err := types.CheckDecimalRange(amount); err != nil {
			return fmt.Errorf("amount for '%s' is out of range: %w", currency, err)
		}
		if amount.IsNegative() || amount.GreaterThan(maxAirtimeAmount) {
			return fmt.Errorf("amount for '%s' is out of range", currency)
		}
	}
	return nil
}

// NewTransferAirtime creates a new airtime transfer action
func NewTransferAirtime(uuid flows.ActionUUID, amounts map[string]decimal.Decimal) *TransferAirtime {
	return &TransferAirtime{
		baseAction: newBaseAction(TypeTransferAirtime, uuid),
		Amounts:    amounts,
	}
}

// Execute executes the transfer action
// Execute runs this action
func (a *TransferAirtime) Execute(ctx context.Context, run flows.Run, step flows.Step, log events.EventLogger) error {
	return executeRequester(ctx, a, run, step, log)
}

// Request returns the request to create the transfer, or nil if it can't be made
func (a *TransferAirtime) Request(ctx context.Context, run flows.Run, step flows.Step, log events.EventLogger) (*flows.ServiceRequest, error) {
	// fail if the contact doesn't have a phone URN we can send airtime to
	telURNs := run.Contact().URNs().WithScheme(urns.Phone.Prefix)
	if len(telURNs) == 0 {
		return nil, a.fail(run, log, events.NewError("can't transfer airtime to contact without a phone number", ""))
	}

	recipient := telURNs[0]

	// if contact's preferred channel is a phone number, use that as the sender
	var sender urns.URN
	channel := run.Contact().PreferredChannel()
	if channel != nil && channel.SupportsScheme(recipient.Scheme) {
		sender, _ = urns.Parse(recipient.Scheme + ":" + channel.Address())
	}

	if _, err := run.Session().Engine().Services().Airtime(run.Session().Assets()); err != nil {
		return nil, a.fail(run, log, events.NewRawError(err))
	}

	// pre-allocate the event UUID so the service can pass it through to the provider as a stable reference
	transferUUID := events.NewEventUUID()

	return services.NewAirtimeCreate(transferUUID, sender, recipient.Identity(), a.Amounts), nil
}

// Respond logs the created transfer and sets the output local to its UUID
func (a *TransferAirtime) Respond(ctx context.Context, run flows.Run, step flows.Step, request *flows.ServiceRequest, response *flows.ServiceResponse, log events.EventLogger) error {
	if response.Error != nil {
		return a.fail(run, log, serviceErrorEvent(response.Error))
	}

	params, result, err := services.ReadAirtimeCreate(request, response)
	if err != nil {
		return a.fail(run, log, events.NewRawError(err))
	}

	evt := events.NewAirtimeCreated(params.TransferUUID, result.Transfer(), result.HTTPLogs)
	log(evt)

	run.Locals().Set(TransferAirtimeOutputLocal, string(evt.UUID()))
	return nil
}

// logs the given error event and clears the output local
func (a *TransferAirtime) fail(run flows.Run, log events.EventLogger, e events.Event) error {
	log(e)
	run.Locals().Set(TransferAirtimeOutputLocal, "")
	return nil
}

func (a *TransferAirtime) Inspect(dependency func(assets.Reference), local func(string), result func(*flows.ResultInfo)) {
	local(TransferAirtimeOutputLocal)
}
