package actions

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/nyaruka/gocommon/httpx"
	"github.com/nyaruka/gocommon/stringsx"
	"github.com/nyaruka/goflow/assets"
	"github.com/nyaruka/goflow/core"
	"github.com/nyaruka/goflow/core/events"
	"github.com/nyaruka/goflow/flows"
	"github.com/nyaruka/goflow/flows/services"
	"golang.org/x/net/http/httpguts"
)

func isValidURL(u string) bool {
	if utf8.RuneCountInString(u) > 8192 {
		return false
	}
	_, err := url.Parse(u)
	return err == nil
}

// approximates the size in bytes of the request as it will be serialized on the wire
func requestSize(method, url string, headers map[string]string, body string) int {
	size := len(method) + len(url) + 12 // request line spaces, version and CRLF
	for key, value := range headers {
		size += len(key) + len(value) + 4 // colon, space and CRLF
	}
	return size + 2 + len(body) // blank line between headers and body
}

func init() {
	registerType(TypeCallWebhook, func() flows.Action { return &CallWebhook{} })
}

// TypeCallWebhook is the type for the call webhook action
const TypeCallWebhook string = "call_webhook"

// CallWebhook can be used to call an external service. The body, header and url fields may be
// templates and will be evaluated at runtime. A [event:webhook_called] event will be created based on
// the results of the HTTP call.
//
// This action always updates the `@webhook` context value: if a call was made it will be the result
// of that call, and if not (e.g. the URL evaluated to something invalid) it will be cleared.
//
// If this action has `result_name` set, a result will be created with that name. The value of the
// result will be the response status code and the category will be `Success` or `Failure`. If the
// response body is valid JSON which is less than 10000 bytes, it will be accessible as `extra` on
// the result.
//
//	{
//	  "uuid": "8eebd020-1af5-431c-b943-aa670fc74da9",
//	  "type": "call_webhook",
//	  "method": "GET",
//	  "url": "http://localhost:49998/?cmd=success",
//	  "headers": {
//	    "Authorization": "Token AAFFZZHH"
//	  },
//	  "result_name": "webhook"
//	}
//
// @action call_webhook
type CallWebhook struct {
	baseAction
	onlineAction

	Method     string            `json:"method"                                   validate:"required,http_method"`
	URL        string            `json:"url"                   engine:"evaluated" validate:"required,max=8192"`
	Headers    map[string]string `json:"headers,omitempty"     engine:"evaluated" validate:"max=10,dive,keys,max=100,endkeys,max=5000"`
	Body       string            `json:"body,omitempty"        engine:"evaluated" validate:"max=20000"`
	ResultName string            `json:"result_name,omitempty"                    validate:"omitempty,result_name"`
}

// NewCallWebhook creates a new call webhook action
func NewCallWebhook(uuid flows.ActionUUID, method string, url string, headers map[string]string, body string, resultName string) *CallWebhook {
	return &CallWebhook{
		baseAction: newBaseAction(TypeCallWebhook, uuid),
		Method:     method,
		URL:        url,
		Headers:    headers,
		Body:       body,
		ResultName: resultName,
	}
}

// Validate validates our action is valid
func (a *CallWebhook) Validate() error {
	for key := range a.Headers {
		if !httpguts.ValidHeaderFieldName(key) {
			return fmt.Errorf("header '%s' is not a valid HTTP header", key)
		}
	}

	return nil
}

// Execute runs this action
func (a *CallWebhook) Execute(ctx context.Context, run flows.Run, step flows.Step, log events.EventLogger) error {
	return executeRequester(ctx, a, run, step, log)
}

// Request returns the request to call the webhook, or nil if it can't be made
func (a *CallWebhook) Request(ctx context.Context, run flows.Run, step flows.Step, log events.EventLogger) (*flows.ServiceRequest, error) {
	// @webhook always reflects this action - cleared now so that if we never get as far as making a call, it isn't
	// left holding the result of a previous call
	run.SetWebhook(nil)

	svc, err := run.Session().Engine().Services().Webhook(run.Session().Assets())
	if err != nil {
		log(events.NewRawError(err))
		return nil, nil
	}

	evaluatedURL, _ := run.EvaluateTemplate(ctx, a.URL, log)
	evaluatedURL = strings.TrimSpace(evaluatedURL)

	if evaluatedURL == "" {
		log(events.NewError("Webhook URL evaluated to empty string", ""))
		return nil, nil
	}

	if !isValidURL(evaluatedURL) {
		truncated := stringsx.TruncateEllipsis(evaluatedURL, 255)
		log(events.NewError(fmt.Sprintf("Webhook URL evaluated to an invalid URL: '%s'", truncated), events.ErrorCodeURLInvalid, "url", truncated))
		return nil, nil
	}

	method := strings.ToUpper(a.Method)

	// substitute any header variables
	headers := make(map[string]string, len(a.Headers))
	for key, value := range a.Headers {
		headers[key], _ = run.EvaluateTemplate(ctx, value, log)
	}

	body := a.Body

	// substitute any body variables (bodies aren't truncated like other templates)
	if body != "" {
		body, _ = run.EvaluateTemplateText(ctx, body, nil, false, log)
	}

	// evaluated bodies aren't truncated like other templates because that could produce invalid JSON, but there
	// has to be an absolute cap on what we're prepared to send - e.g. a body template that embeds @webhook
	// multiple times could otherwise evaluate to something enormous - so we limit the overall request size
	maxRequestBytes := run.Session().Engine().Options().MaxRequestBytes
	if size := requestSize(method, evaluatedURL, headers, body); maxRequestBytes > 0 && size > maxRequestBytes {
		log(events.NewError(fmt.Sprintf("Webhook request evaluated to %d bytes, exceeding the limit of %d", size, maxRequestBytes), events.ErrorCodeWebhookRequestSize, "size", strconv.Itoa(size), "limit", strconv.Itoa(maxRequestBytes)))
		return nil, nil
	}

	// in theory this can't fail because we've already validated the URL.. but just in case
	parsed, err := url.Parse(evaluatedURL)
	if err != nil {
		log(events.NewRawError(err))
		return nil, nil
	}

	// the service decides which domains are blocked for this session's workspace
	if svc.IsBlocked(parsed) {
		log(events.NewError(fmt.Sprintf("Webhook calls to %s are not allowed", parsed.Hostname()), events.ErrorCodeURLBlocked, "hostname", parsed.Hostname()))
		return nil, nil
	}

	return services.NewWebhookCall(method, evaluatedURL, headers, body), nil
}

// Respond logs the call and sets @webhook from its result
func (a *CallWebhook) Respond(ctx context.Context, run flows.Run, step flows.Step, request *flows.ServiceRequest, response *flows.ServiceResponse, log events.EventLogger) error {
	if response.Error != "" {
		log(events.NewRawError(errors.New(response.Error)))
		return nil
	}

	result, err := services.ReadWebhookCall(response)
	if err != nil {
		log(events.NewRawError(err))
		return nil
	}

	callErr := logCallError(result, run, log)

	if result.Trace != nil {
		trace := result.Trace.HTTP()
		call := flows.NewWebhookCall(trace)
		status := callStatus(trace, callErr, false)

		log(events.NewWebhookCalled(trace, status, ""))

		if a.ResultName != "" {
			a.saveLegacyWebhookResult(run, step, a.ResultName, call, status, log)
		}

		run.SetWebhook(call)
	}

	return nil
}

func (a *CallWebhook) Inspect(dependency func(assets.Reference), local func(string), result func(*flows.ResultInfo)) {
	if a.ResultName != "" {
		result(flows.NewResultInfo(a.ResultName, webhookCategories))
	}
}

// logs the error, if any, of a call made by the webhook service, and returns it - a response exceeding the size limit
// is only a warning because the call is still recorded (as a connection error) and the flow routes on that as usual
func logCallError(result *services.WebhookResult, run flows.Run, log events.EventLogger) error {
	if result.Error == "" {
		return nil
	}

	if result.ResponseTooLarge {
		maxResponseBytes := run.Session().Engine().Options().MaxResponseBytes
		log(events.NewWarning(fmt.Sprintf("Webhook response exceeded the limit of %d bytes", maxResponseBytes), events.WarningCodeWebhookResponseSize, "limit", strconv.Itoa(maxResponseBytes)))
	} else {
		log(events.NewError(result.Error, ""))
	}
	return errors.New(result.Error)
}

// determines the webhook status from the HTTP status code
func callStatus(t *httpx.Trace, err error, isResthook bool) core.CallStatus {
	if t.Response == nil || err != nil {
		return core.CallStatusConnectionError
	}
	if isResthook && t.Response.StatusCode == http.StatusGone {
		// https://zapier.com/developer/documentation/v2/rest-hooks/
		return core.CallStatusSubscriberGone
	}
	if t.Response.StatusCode/100 == 2 {
		return core.CallStatusSuccess
	}
	return core.CallStatusResponseError
}
