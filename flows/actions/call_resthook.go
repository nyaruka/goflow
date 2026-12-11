package actions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/nyaruka/gocommon/httpx"
	"github.com/nyaruka/goflow/assets"
	"github.com/nyaruka/goflow/core"
	"github.com/nyaruka/goflow/core/events"
	"github.com/nyaruka/goflow/flows"
	"github.com/nyaruka/goflow/flows/services"
)

// ResthookPayload is the POST payload used by resthooks
const ResthookPayload = `@(json(object(
  "contact", object("uuid", contact.uuid, "name", contact.name, "urn", contact.urn, "language", contact.language),
  "flow", run.flow,
  "path", run.path,
  "results", foreach_value(results, extract_object, "category", "category_localized", "created_on", "input", "name", "node_uuid", "value"),
  "run", object("uuid", run.uuid, "created_on", run.created_on),
  "input", if(
    input,
    object(
      "attachments", foreach(input.attachments, attachment_parts),
      "channel", input.channel,
      "created_on", input.created_on,
      "text", input.text,
      "type", input.type,
      "urn", if(
        input.urn,
        object(
          "display", default(format_urn(input.urn), ""),
          "path", urn_parts(input.urn).path,
          "scheme", urn_parts(input.urn).scheme
        ),
        null
      ),
      "uuid", input.uuid
    ),
    null
  ),
  "channel", default(input.channel, null)
)))`

func init() {
	registerType(TypeCallResthook, func() flows.Action { return &CallResthook{} })
}

// TypeCallResthook is the type for the call resthook action
const TypeCallResthook string = "call_resthook"

// CallResthook can be used to call a resthook. A [event:resthook_called] event will be created with
// the payload sent to subscribers, and a [event:webhook_called] event will be created for each
// subscriber called. If the resthook isn't found, this action does nothing.
//
// This action always updates the `@webhook` context value: one of the subscriber calls (prioritizing
// failures) is picked as the result of the action, and if there were no subscriber calls, it will be
// cleared.
//
// If this action has `result_name` set, a result will be created from the picked call in the same
// way as for [action:call_webhook].
//
//	{
//	  "uuid": "8eebd020-1af5-431c-b943-aa670fc74da9",
//	  "type": "call_resthook",
//	  "resthook": "new-registration"
//	}
//
// @action call_resthook
type CallResthook struct {
	baseAction
	onlineAction

	Resthook   string `json:"resthook"              validate:"required,max=1000"`
	ResultName string `json:"result_name,omitempty" validate:"omitempty,result_name"`
}

// NewCallResthook creates a new call resthook action
func NewCallResthook(uuid flows.ActionUUID, resthook string, resultName string) *CallResthook {
	return &CallResthook{
		baseAction: newBaseAction(TypeCallResthook, uuid),
		Resthook:   resthook,
		ResultName: resultName,
	}
}

// Execute runs this action
func (a *CallResthook) Execute(ctx context.Context, run flows.Run, step flows.Step, log events.EventLogger) error {
	return executeRequester(ctx, a, run, step, log)
}

// Request returns the request to post to the resthook's subscribers, or nil if there are none
func (a *CallResthook) Request(ctx context.Context, run flows.Run, step flows.Step, log events.EventLogger) (*flows.ServiceRequest, error) {
	// @webhook always reflects this action - cleared now so that if we never get as far as making a call, it isn't
	// left holding the result of a previous call
	run.SetWebhook(nil)

	// NOOP if resthook doesn't exist
	resthook := run.Session().Assets().Resthooks().FindBySlug(a.Resthook)
	if resthook == nil {
		return nil, nil
	}

	// build our payload (not truncated)
	payload, _ := run.EvaluateTemplateText(ctx, ResthookPayload, nil, false, log)

	// check the payload is valid JSON - it ends up in the session so needs to be valid
	if !json.Valid([]byte(payload)) {
		return nil, fmt.Errorf("resthook payload evaluation produced invalid JSON: %s", payload)
	}

	// regardless of what subscriber calls we make, we need to record the payload that would be sent
	log(events.NewResthookCalled(a.Resthook, []byte(payload)))

	// the payload is recorded without needing the service, so only subscriber calls depend on it
	if len(resthook.Subscribers()) == 0 {
		return nil, nil
	}

	if _, err := run.Session().Engine().Services().Webhook(run.Session().Assets()); err != nil {
		log(events.NewRawError(err))
		return nil, nil
	}

	return services.NewWebhookResthook(resthook.Subscribers(), payload), nil
}

// Respond logs each subscriber call and sets @webhook from the one picked as the result
func (a *CallResthook) Respond(ctx context.Context, run flows.Run, step flows.Step, request *flows.ServiceRequest, response *flows.ServiceResponse, log events.EventLogger) error {
	if response.Error != "" {
		log(events.NewRawError(errors.New(response.Error)))
		return nil
	}

	result, err := services.ReadWebhookResthook(response)
	if err != nil {
		log(events.NewRawError(err))
		return nil
	}

	calls := make([]*httpx.Trace, 0, len(result.Calls))

	for _, c := range result.Calls {
		logCallError(c, run, log)

		if c.Trace != nil {
			trace := c.Trace.HTTP()
			calls = append(calls, trace)
			log(events.NewWebhookCalled(trace, callStatus(trace, nil, true), a.Resthook))
		}
	}

	// a subscriber that couldn't be posted to stops the action
	if result.Error != "" {
		log(events.NewRawError(errors.New(result.Error)))
		return nil
	}

	asResult := a.pickResultCall(calls)
	var call *flows.WebhookCall
	if asResult != nil {
		call = flows.NewWebhookCall(asResult)
	}

	run.SetWebhook(call)

	if a.ResultName != "" && call != nil {
		a.saveLegacyWebhookResult(run, step, a.ResultName, call, callStatus(asResult, nil, true), log)
	}

	return nil
}

// picks one of the resthook calls to become the result generated by this action
func (a *CallResthook) pickResultCall(calls []*httpx.Trace) *httpx.Trace {
	var lastSuccess, last410, lastFailure *httpx.Trace

	for _, call := range calls {
		status := callStatus(call, nil, true)

		if status == core.CallStatusSuccess {
			lastSuccess = call
		} else if status == core.CallStatusSubscriberGone {
			last410 = call
		} else {
			lastFailure = call
		}
	}

	// 1. if we got one or more errors (non-410, non-200), result is last failure
	// 2. if we no errors, no 410s, but at least one success, result is last success
	// 3. if we only got 410s, result is last 410
	if lastFailure != nil {
		return lastFailure
	} else if lastSuccess != nil {
		return lastSuccess
	}
	return last410
}

func (a *CallResthook) Inspect(dependency func(assets.Reference), local func(string), result func(*flows.ResultInfo)) {
	if a.ResultName != "" {
		result(flows.NewResultInfo(a.ResultName, webhookCategories))
	}
}
