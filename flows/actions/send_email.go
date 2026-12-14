package actions

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/nyaruka/gocommon/uuids"
	"github.com/nyaruka/goflow/core/events"
	"github.com/nyaruka/goflow/flows"
	"github.com/nyaruka/goflow/flows/services"
)

func init() {
	registerType(TypeSendEmail, func() flows.Action { return &SendEmail{} })
}

// TypeSendEmail is the type for the send email action
const TypeSendEmail string = "send_email"

// SendEmail can be used to send an email to one or more recipients. The subject, body and addresses
// can all contain expressions.
//
// An [event:email_sent] event will be created if the email could be sent.
//
//	{
//	  "uuid": "8eebd020-1af5-431c-b943-aa670fc74da9",
//	  "type": "send_email",
//	  "addresses": ["@urns.mailto"],
//	  "subject": "Here is your activation token",
//	  "body": "Your activation token is @contact.fields.activation_token"
//	}
//
// @action send_email
type SendEmail struct {
	baseAction
	onlineAction

	Addresses []string `json:"addresses" validate:"required,min=1,dive,max=1000" engine:"evaluated"`
	Subject   string   `json:"subject"   validate:"required,max=1000"            engine:"localized,evaluated"`
	Body      string   `json:"body"      validate:"required,max=10000"           engine:"localized,evaluated"`
}

// NewSendEmail creates a new send email action
func NewSendEmail(uuid flows.ActionUUID, addresses []string, subject string, body string) *SendEmail {
	return &SendEmail{
		baseAction: newBaseAction(TypeSendEmail, uuid),
		Addresses:  addresses,
		Subject:    subject,
		Body:       body,
	}
}

// Execute creates the email events
func (a *SendEmail) Execute(ctx context.Context, run flows.Run, step flows.Step, log events.EventLogger) error {
	return executeRequester(ctx, a, run, step, log)
}

// Request returns the request to send the email, or nil if there's nothing to send
func (a *SendEmail) Request(ctx context.Context, run flows.Run, step flows.Step, log events.EventLogger) (*flows.ServiceRequest, error) {
	// without a service nothing can be sent, so the only error worth reporting is that
	if _, err := run.Session().Engine().Services().Email(run.Session().Assets()); err != nil {
		log(events.NewRawError(err))
		return nil, nil
	}

	localizedSubject, _ := run.GetText(uuids.UUID(a.UUID()), "subject", a.Subject)
	evaluatedSubject, _ := run.EvaluateTemplate(ctx, localizedSubject, log)

	// make sure the subject is single line - replace '\t\n\r\f\v' to ' '
	evaluatedSubject = regexp.MustCompile(`\s+`).ReplaceAllString(evaluatedSubject, " ")
	evaluatedSubject = strings.TrimSpace(evaluatedSubject)

	if evaluatedSubject == "" {
		log(events.NewError("Email subject evaluated to empty string, skipping", ""))
		return nil, nil
	}

	localizedBody, _ := run.GetText(uuids.UUID(a.UUID()), "body", a.Body)
	evaluatedBody, _ := run.EvaluateTemplate(ctx, localizedBody, log)
	if evaluatedBody == "" {
		log(events.NewError("Email body evaluated to empty string, skipping", ""))
		return nil, nil
	}

	evaluatedAddresses := make([]string, 0)

	for _, address := range a.Addresses {
		evaluatedAddress, _ := run.EvaluateTemplate(ctx, address, log)
		if evaluatedAddress == "" {
			log(events.NewError("Email address evaluated to empty string, skipping", ""))
			continue
		}

		// strip mailto prefix if this is an email URN
		evaluatedAddress = strings.TrimPrefix(evaluatedAddress, "mailto:")

		evaluatedAddresses = append(evaluatedAddresses, evaluatedAddress)
	}

	// nothing to do if there are no addresses
	if len(evaluatedAddresses) == 0 {
		return nil, nil
	}

	return services.NewEmailSend(evaluatedAddresses, evaluatedSubject, evaluatedBody), nil
}

// Respond logs whether the email was sent
func (a *SendEmail) Respond(ctx context.Context, run flows.Run, step flows.Step, request *flows.ServiceRequest, response *flows.ServiceResponse, log events.EventLogger) error {
	if response.Error != nil {
		evt := serviceErrorEvent(response.Error)
		evt.Text = fmt.Sprintf("Unable to send email: %s", evt.Text)
		log(evt)
		return nil
	}

	params, err := services.ReadEmailSend(request)
	if err != nil {
		log(events.NewRawError(err))
		return nil
	}

	log(events.NewEmailSent(params.Addresses, params.Subject, params.Body))
	return nil
}
