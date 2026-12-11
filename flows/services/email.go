package services

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/nyaruka/gocommon/jsonx"
	"github.com/nyaruka/goflow/flows"
)

// Email is the service of requests done by the engine's email service
const Email = "email"

// FunctionEmailSend is the function of requests which send an email
const FunctionEmailSend = "send"

// EmailSendParams are the params of a request to send an email
type EmailSendParams struct {
	Addresses []string `json:"addresses"`
	Subject   string   `json:"subject"`
	Body      string   `json:"body"`
}

// NewEmailSend creates a request to send an email
func NewEmailSend(addresses []string, subject, body string) *flows.ServiceRequest {
	params := &EmailSendParams{Addresses: addresses, Subject: subject, Body: body}

	return &flows.ServiceRequest{Service: Email, Function: FunctionEmailSend, Params: jsonx.MustMarshal(params)}
}

// ReadEmailSend reads the params of a request to send an email
func ReadEmailSend(request *flows.ServiceRequest) (*EmailSendParams, error) {
	return readParams(request.Params, &EmailSendParams{})
}

// NewEmailClient returns a client which does email requests with the given email service
func NewEmailClient(svc flows.EmailService) flows.ServiceClient {
	return &emailClient{svc: svc}
}

type emailClient struct {
	svc flows.EmailService
}

func (c *emailClient) Do(ctx context.Context, function string, params json.RawMessage) (json.RawMessage, error) {
	switch function {
	case FunctionEmailSend:
		p, err := readParams(params, &EmailSendParams{})
		if err != nil {
			return nil, err
		}

		if err := c.svc.Send(ctx, p.Addresses, p.Subject, p.Body); err != nil {
			return nil, err
		}

		return json.RawMessage(`{}`), nil
	}

	return nil, fmt.Errorf("no such function %s", function)
}
