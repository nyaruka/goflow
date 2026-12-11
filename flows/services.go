package flows

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"

	"github.com/nyaruka/gocommon/dates"
	"github.com/nyaruka/gocommon/httpx"
	"github.com/nyaruka/gocommon/i18n"
	"github.com/nyaruka/gocommon/urns"
	"github.com/nyaruka/goflow/core"
	"github.com/nyaruka/goflow/core/events"

	"github.com/shopspring/decimal"
)

// Services groups together interfaces for several services whose implementation is provided outside of the flow engine.
type Services interface {
	Email(SessionAssets) (EmailService, error)
	Webhook(SessionAssets) (WebhookService, error)
	Model(*core.Model) (ModelService, error)
	Airtime(SessionAssets) (AirtimeService, error)

	// Client returns a client of the service which does the given request
	Client(SessionAssets, *ServiceRequest) (ServiceClient, error)
}

// ServiceRequest is a request to a service in a form which can be stored and done later, somewhere else. Its params
// and the result of its response are in the form the engine defines for each function of each service.
type ServiceRequest struct {
	Service  string          `json:"service"`
	Ref      string          `json:"ref,omitempty"`
	Function string          `json:"function"`
	Params   json.RawMessage `json:"params,omitempty"`
}

// ServiceResponse is the response to a service request, with either its result or an error
type ServiceResponse struct {
	Result    json.RawMessage `json:"result,omitempty"`
	Error     string          `json:"error,omitempty"`
	ElapsedMS int64           `json:"elapsed_ms,omitempty"`
}

// DeferredRequest is a service request which the engine has left for the caller to do. The session can't continue
// until the caller responds with its response.
type DeferredRequest struct {
	UUID    ServiceRequestUUID `json:"uuid"`
	Request *ServiceRequest    `json:"request"`
}

// ServiceClient does service requests with a particular service
type ServiceClient interface {
	Do(ctx context.Context, function string, params json.RawMessage) (json.RawMessage, error)
}

// DoServiceRequest does the given request with the given services and returns its response
func DoServiceRequest(ctx context.Context, svcs Services, sa SessionAssets, request *ServiceRequest) *ServiceResponse {
	client, err := svcs.Client(sa, request)
	if err != nil {
		return &ServiceResponse{Error: err.Error()}
	}

	start := dates.Now()

	result, err := client.Do(ctx, request.Function, request.Params)
	if err != nil {
		return &ServiceResponse{Error: err.Error(), ElapsedMS: dates.Since(start).Milliseconds()}
	}

	return &ServiceResponse{Result: result, ElapsedMS: dates.Since(start).Milliseconds()}
}

// EmailService provides email functionality to the engine
type EmailService interface {
	Send(ctx context.Context, addresses []string, subject, body string) error
}

// WebhookService provides webhook functionality to the engine
type WebhookService interface {
	// Call makes the given HTTP request and returns the trace
	Call(request *http.Request) (*httpx.Trace, error)

	// IsBlocked returns whether the given URL is in a blocked domain and shouldn't be called from flows
	IsBlocked(u *url.URL) bool
}

// ModelService provides model functionality to the engine
type ModelService interface {
	Generate(ctx context.Context, instructions, input string, maxTokens int) (*core.ModelResponse, error)

	// Classify picks which of the given options best fits the input, with a confidence that flows compare against a
	// minimum. It always picks one of the options, so input that fits none of them should get a low confidence rather
	// than an error. Services must approximate a confidence if the model doesn't provide one.
	Classify(ctx context.Context, input string, options []*core.ClassifierOption) (*core.Classification, error)

	// Translate translates each item's strings from the source language, which is und or mul if not known, to the
	// target language, leaving @ expressions untranslated. An item whose strings can't all be translated is omitted
	// from the result rather than being an error.
	Translate(ctx context.Context, source, target i18n.Language, items map[string][]string) (*core.Translation, error)
}

// AirtimeService provides airtime functionality to the engine
type AirtimeService interface {
	// Create initiates a new airtime transfer to the given URN. For providers with a two-step lifecycle,
	// this submits the transaction in an unconfirmed state and returns its identifier in ExternalID; the
	// host then calls Confirm to actually trigger the send. For providers that initiate immediately, this
	// method does the send and Confirm is a no-op.
	//
	// transferUUID is pre-allocated by the caller and is the UUID that will be assigned to the resulting
	// airtime_created event; implementations may pass it to the provider as their own reference (e.g.
	// DT One's external_id field) so that subsequent provider callbacks can be correlated back to the
	// event/transfer by the host without needing the provider's transaction id.
	Create(ctx context.Context, transferUUID events.EventUUID, sender urns.URN, recipient urns.URN, amounts map[string]decimal.Decimal, logHTTP core.HTTPLogCallback) (*core.AirtimeTransfer, error)

	// Confirm completes initiation of a transfer previously surfaced by Create. Hosts typically call
	// Confirm after the session commits, so the airtime is only actually sent once the surrounding work
	// is durably recorded. Implementations whose Create already triggers the send should make Confirm a
	// no-op.
	//
	// The transfer argument is the value Create returned. Implementations are expected to use whichever
	// fields they need (typically ExternalID) to address the provider transaction. Confirm should only be
	// invoked for transfers that Create returned without error; hosts should not call Confirm on a
	// partially-populated transfer left over from a failed Create.
	//
	// Confirm is not required to be idempotent — implementations may return an error on a duplicate
	// confirmation. Hosts that need at-most-once delivery semantics should ensure Confirm is called at
	// most once per transfer. On error, the airtime was not sent; hosts are responsible for surfacing
	// that to their users.
	Confirm(ctx context.Context, transfer *core.AirtimeTransfer, logHTTP core.HTTPLogCallback) error
}
