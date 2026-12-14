package flows

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/nyaruka/gocommon/dates"
	"github.com/nyaruka/gocommon/httpx"
	"github.com/nyaruka/gocommon/i18n"
	"github.com/nyaruka/gocommon/urns"
	"github.com/nyaruka/goflow/core"
	"github.com/nyaruka/goflow/core/events"
	"github.com/nyaruka/goflow/utils"

	"github.com/shopspring/decimal"
)

// Services groups together interfaces for several services whose implementation is provided outside of the flow engine.
type Services interface {
	Email(SessionAssets) (EmailService, error)
	Webhook(SessionAssets) (WebhookService, error)
	Model(*core.Model) (ModelService, error)
	Airtime(SessionAssets) (AirtimeService, error)
}

// DoRequest does the given request with the given services, and returns its response
func DoRequest(ctx context.Context, svcs Services, sa SessionAssets, request ServiceRequest) *ServiceResponse {
	start := dates.Now()

	result, err := request.Do(ctx, svcs, sa)
	if err != nil {
		return &ServiceResponse{Error: AsServiceError(err), ElapsedMS: dates.Since(start).Milliseconds()}
	}
	return &ServiceResponse{Result: result, ElapsedMS: dates.Since(start).Milliseconds()}
}

// ServiceRequest is a request to a service, which can be stored and done later, somewhere else
type ServiceRequest interface {
	utils.Typed

	// Do does this request with the given services, returning its result
	Do(context.Context, Services, SessionAssets) (any, error)

	// ReadResult reads a result of this request from JSON
	ReadResult(json.RawMessage) (any, error)
}

// ServiceResponse is the response to a service request, with either its result or an error
type ServiceResponse struct {
	Result    any           `json:"result,omitempty"`
	Error     *ServiceError `json:"error,omitempty"`
	ElapsedMS int64         `json:"elapsed_ms,omitempty"`
}

// PendingRequest is a service request at which a session is suspended. The caller makes it and continues the session
// with its response.
type PendingRequest struct {
	UUID    ServiceRequestUUID
	Request ServiceRequest
}

// ServiceError is an error from a service, in the form of the error event it becomes in the flow. Services return one
// to give an error a code which flows and editors can recognize.
type ServiceError struct {
	Text  string            `json:"text"`
	Code  string            `json:"code,omitempty"`
	Extra map[string]string `json:"extra,omitempty"`
}

// NewServiceError creates a new service error, with extra values given as key/value pairs
func NewServiceError(text, code string, extra ...string) *ServiceError {
	var m map[string]string
	if len(extra) > 0 {
		m = make(map[string]string, len(extra)/2)
		for i := 0; i+1 < len(extra); i += 2 {
			m[extra[i]] = extra[i+1]
		}
	}
	return &ServiceError{Text: text, Code: code, Extra: m}
}

func (e *ServiceError) Error() string { return e.Text }

// AsServiceError returns the given error as a service error, keeping the code and extra of one a service returned
func AsServiceError(err error) *ServiceError {
	var se *ServiceError
	if errors.As(err, &se) {
		return se
	}
	return &ServiceError{Text: err.Error()}
}

// EmailService provides email functionality to the engine
type EmailService interface {
	Send(ctx context.Context, addresses []string, subject, body string) error
}

// WebhookService provides webhook functionality to the engine
type WebhookService interface {
	// Call makes the given HTTP request and returns the trace. It can refuse a request, e.g. to a blocked domain, by
	// returning a ServiceError with a code and no trace. A response which exceeds the service's size limit is
	// returned with its body discarded and a WebhookResponseSizeError.
	Call(request *http.Request) (*httpx.Trace, error)
}

// WebhookResponseSizeError is the error from a webhook service when a response exceeds its size limit
type WebhookResponseSizeError struct {
	Limit int
}

func (e *WebhookResponseSizeError) Error() string {
	return fmt.Sprintf("response body exceeds size limit of %d bytes", e.Limit)
}

func (e *WebhookResponseSizeError) Unwrap() error { return httpx.ErrResponseSize }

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
