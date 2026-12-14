package requests

import (
	"context"
	"encoding/json"

	"github.com/nyaruka/goflow/flows"
)

func init() {
	registerType(TypeEmailSend, func() flows.ServiceRequest { return &EmailSend{} })
}

// TypeEmailSend is the type of a request to send an email
const TypeEmailSend string = "email_send"

// EmailSend is a request to send an email. It has no result.
type EmailSend struct {
	baseRequest

	Addresses []string `json:"addresses" validate:"required,min=1"`
	Subject   string   `json:"subject"`
	Body      string   `json:"body"`
}

// NewEmailSend creates a new request to send an email
func NewEmailSend(addresses []string, subject, body string) *EmailSend {
	return &EmailSend{baseRequest: newBaseRequest(TypeEmailSend), Addresses: addresses, Subject: subject, Body: body}
}

// Do does this request with the email service
func (r *EmailSend) Do(ctx context.Context, svcs flows.Services, sa flows.SessionAssets) (any, error) {
	svc, err := svcs.Email(sa)
	if err != nil {
		return nil, err
	}
	return nil, svc.Send(ctx, r.Addresses, r.Subject, r.Body)
}

// ReadResult reads the result of a response to this request
func (r *EmailSend) ReadResult(data json.RawMessage) (any, error) { return nil, nil }
