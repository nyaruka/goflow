package actions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/nyaruka/gocommon/jsonx"
	"github.com/nyaruka/goflow/assets"
	"github.com/nyaruka/goflow/core"
	"github.com/nyaruka/goflow/core/events"
	"github.com/nyaruka/goflow/flows"
)

func init() {
	registerType(TypeCallLLM, func() flows.Action { return &CallLLM{} })
}

// TypeCallLLM is the type for the call LLM action
const TypeCallLLM string = "call_llm"

// ModelErrorOutput is the output used when a model call fails
const ModelErrorOutput = "<ERROR>"

// CallLLM can be used to call an LLM. The instructions and input fields may be templates and will
// be evaluated at runtime.
//
// An [event:llm_called] event will be created if the model could be called. The action sets the local
// specified by `output_local` to the output of the LLM, or to `<ERROR>` if the call failed.
//
//	{
//	  "uuid": "8eebd020-1af5-431c-b943-aa670fc74da9",
//	  "type": "call_llm",
//	  "llm": {
//	    "uuid": "14115c03-b4c5-49e2-b9ac-390c43e9d7ce",
//	    "name": "GPT-4"
//	  },
//	  "instructions": "Categorize the following text as positive or negative",
//	  "input": "@input.text",
//	  "output_local": "_llm_output"
//	}
//
// @action call_llm
type CallLLM struct {
	baseAction
	onlineAction

	LLM          *assets.ModelReference `json:"llm"          validate:"required"`
	Instructions string                 `json:"instructions" validate:"required,max=10000"  engine:"evaluated"`
	Input        string                 `json:"input"        validate:"max=10000"           engine:"evaluated"`
	OutputLocal  string                 `json:"output_local" validate:"required,local_ref"`
}

// NewCallLLM creates a new call LLM action
func NewCallLLM(uuid flows.ActionUUID, llm *assets.ModelReference, instructions, input, outputLocal string) *CallLLM {
	return &CallLLM{
		baseAction:   newBaseAction(TypeCallLLM, uuid),
		LLM:          llm,
		Instructions: instructions,
		Input:        input,
		OutputLocal:  outputLocal,
	}
}

// Execute runs this action
func (a *CallLLM) Execute(ctx context.Context, run flows.Run, step flows.Step, log events.EventLogger) error {
	return executeRequester(ctx, a, run, step, log)
}

// what the action needs to keep while its call is made, because the call's params belong to the model service
type callLLMState struct {
	Instructions string `json:"instructions"`
	Input        string `json:"input"`
}

// Request returns the call to the LLM, or nil if it can't be made
func (a *CallLLM) Request(ctx context.Context, run flows.Run, step flows.Step, log events.EventLogger) (*flows.ServiceCall, json.RawMessage) {
	model, svc := a.service(run, log)
	if svc == nil {
		return nil, nil
	}

	// substitute any variables in our instructions and input
	instructions, _ := run.EvaluateTemplate(ctx, a.Instructions, log)
	input, _ := run.EvaluateTemplate(ctx, a.Input, log)

	request, err := svc.PrepareGenerate(instructions, input, 2500)
	if err != nil {
		log(events.NewRawError(err))
		run.Locals().Set(a.OutputLocal, ModelErrorOutput)
		return nil, nil
	}

	call := &flows.ServiceCall{Service: flows.ServiceLLM, Ref: string(model.UUID()), ServiceRequest: *request}

	return call, jsonx.MustMarshal(&callLLMState{Instructions: instructions, Input: input})
}

// Respond sets the output local from the result of the call to the LLM
func (a *CallLLM) Respond(ctx context.Context, run flows.Run, step flows.Step, state json.RawMessage, result *flows.ServiceResult, log events.EventLogger) (*flows.ServiceCall, json.RawMessage, error) {
	st := &callLLMState{}
	if err := json.Unmarshal(state, st); err != nil {
		return nil, nil, fmt.Errorf("error reading call_llm state: %w", err)
	}

	if result.Error != "" {
		log(events.NewRawError(errors.New(result.Error)))
		run.Locals().Set(a.OutputLocal, ModelErrorOutput)
		return nil, nil, nil
	}

	// the model service which prepared the call is the one which can read its response
	model, svc := a.service(run, log)
	if svc == nil {
		return nil, nil, nil
	}

	resp, err := svc.ParseGenerate(result.Response)
	if err != nil {
		log(events.NewRawError(err))
		run.Locals().Set(a.OutputLocal, ModelErrorOutput)
		return nil, nil, nil
	}

	log(events.NewLLMCalled(model.Reference(), st.Instructions, st.Input, resp, time.Duration(result.ElapsedMS)*time.Millisecond))

	run.Locals().Set(a.OutputLocal, resp.Output)
	return nil, nil, nil
}

// gets the model and its service, or logs why they can't be used and sets the output local to an error
func (a *CallLLM) service(run flows.Run, log events.EventLogger) (*core.Model, flows.ModelService) {
	model := run.Session().Assets().Models().Get(a.LLM.UUID)
	if model == nil {
		log(events.NewDependencyError(a.LLM))
		run.Locals().Set(a.OutputLocal, ModelErrorOutput)
		return nil, nil
	}
	if !model.HasRole(assets.ModelRoleGenerate) {
		log(events.NewError(fmt.Sprintf("model %s does not have the generate role", a.LLM.UUID), ""))
		run.Locals().Set(a.OutputLocal, ModelErrorOutput)
		return nil, nil
	}

	svc, err := run.Session().Engine().Services().Model(model)
	if err != nil {
		log(events.NewRawError(err))
		run.Locals().Set(a.OutputLocal, ModelErrorOutput)
		return nil, nil
	}

	return model, svc
}

func (a *CallLLM) Inspect(dependency func(assets.Reference), local func(string), result func(*flows.ResultInfo)) {
	dependency(a.LLM)
	local(a.OutputLocal)
}
