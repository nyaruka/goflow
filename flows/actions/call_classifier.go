package actions

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/nyaruka/goflow/assets"
	"github.com/nyaruka/goflow/core"
	"github.com/nyaruka/goflow/core/events"
	"github.com/nyaruka/goflow/flows"
	"github.com/nyaruka/goflow/flows/services"
)

func init() {
	registerType(TypeCallClassifier, func() flows.Action { return &CallClassifier{} })
}

// TypeCallClassifier is the type for the call classifier action
const TypeCallClassifier string = "call_classifier"

// ClassifierNoneOutput is the output used when the model isn't confident enough in any option
const ClassifierNoneOutput = "<NONE>"

// CallClassifier can be used to classify input as one of a set of options using a model. The input field may be a
// template and will be evaluated at runtime. Each option can have a description to help the model decide whether it
// fits.
//
// A [event:classifier_called] event will be created if the model could be called. The action sets the local specified
// by `output_local` to the name of the chosen option, or to `<ERROR>` if the call failed. The model always chooses one
// of the options, so if its confidence in that option is below `required_confidence` (`none`, `low`, `medium` or `high`),
// the local is set to `<NONE>` instead. A `required_confidence` of `none` accepts every choice, so the local is never
// `<NONE>`.
//
//	{
//	  "uuid": "8eebd020-1af5-431c-b943-aa670fc74da9",
//	  "type": "call_classifier",
//	  "model": {
//	    "uuid": "14115c03-b4c5-49e2-b9ac-390c43e9d7ce",
//	    "name": "GPT-4"
//	  },
//	  "input": "@input.text",
//	  "options": [
//	    {"name": "Flights", "description": "Booking or changing flights"},
//	    {"name": "Hotels", "description": "Booking or changing hotel rooms"}
//	  ],
//	  "required_confidence": "medium",
//	  "output_local": "_classification"
//	}
//
// @action call_classifier
type CallClassifier struct {
	baseAction
	onlineAction

	Model              *assets.ModelReference    `json:"model"               validate:"required"`
	Input              string                    `json:"input"               validate:"max=10000"                          engine:"evaluated"`
	Options            []*core.ClassifierOption  `json:"options"             validate:"required,min=1,max=10,unique=Name,dive"`
	RequiredConfidence core.ClassifierConfidence `json:"required_confidence" validate:"required,classifier_confidence"`
	OutputLocal        string                    `json:"output_local"        validate:"required,local_ref"`
}

// NewCallClassifier creates a new call classifier action
func NewCallClassifier(uuid flows.ActionUUID, model *assets.ModelReference, input string, options []*core.ClassifierOption, requiredConfidence core.ClassifierConfidence, outputLocal string) *CallClassifier {
	return &CallClassifier{
		baseAction:         newBaseAction(TypeCallClassifier, uuid),
		Model:              model,
		Input:              input,
		Options:            options,
		RequiredConfidence: requiredConfidence,
		OutputLocal:        outputLocal,
	}
}

// Validate validates our action is valid
func (a *CallClassifier) Validate() error {
	for _, o := range a.Options {
		if o.Name == ModelErrorOutput || o.Name == ClassifierNoneOutput {
			return fmt.Errorf("options can't include %s", o.Name)
		}
	}
	return nil
}

// Execute runs this action
func (a *CallClassifier) Execute(ctx context.Context, run flows.Run, step flows.Step, log events.EventLogger) error {
	return executeRequester(ctx, a, run, step, log)
}

// Request returns the request to the model, or nil if it can't be made
func (a *CallClassifier) Request(ctx context.Context, run flows.Run, step flows.Step, log events.EventLogger) (*flows.ServiceRequest, error) {
	model := run.Session().Assets().Models().Get(a.Model.UUID)
	if model == nil {
		return nil, a.fail(run, log, events.NewDependencyError(a.Model))
	}
	if !model.HasRole(assets.ModelRoleClassify) {
		return nil, a.fail(run, log, events.NewError(fmt.Sprintf("model %s does not have the classify role", a.Model.UUID), ""))
	}

	if _, err := run.Session().Engine().Services().Model(model); err != nil {
		return nil, a.fail(run, log, events.NewRawError(err))
	}

	input, _ := run.EvaluateTemplate(ctx, a.Input, log)

	return services.NewLLMClassify(model.UUID(), input, a.Options), nil
}

// Respond sets the output local from the response of the model
func (a *CallClassifier) Respond(ctx context.Context, run flows.Run, step flows.Step, request *flows.ServiceRequest, response *flows.ServiceResponse, log events.EventLogger) error {
	if response.Error != "" {
		return a.fail(run, log, events.NewRawError(errors.New(response.Error)))
	}

	model := run.Session().Assets().Models().Get(a.Model.UUID)
	if model == nil {
		return a.fail(run, log, events.NewDependencyError(a.Model))
	}

	params, cls, err := services.ReadLLMClassify(request, response)
	if err != nil {
		return a.fail(run, log, events.NewRawError(err))
	}

	log(events.NewClassifierCalled(model.Reference(), params.Input, params.Options, cls, time.Duration(response.ElapsedMS)*time.Millisecond))

	if !cls.Confidence.Meets(a.RequiredConfidence) {
		run.Locals().Set(a.OutputLocal, ClassifierNoneOutput)
	} else {
		run.Locals().Set(a.OutputLocal, cls.Option)
	}
	return nil
}

// logs the given error event and sets the output local to an error
func (a *CallClassifier) fail(run flows.Run, log events.EventLogger, e events.Event) error {
	log(e)
	run.Locals().Set(a.OutputLocal, ModelErrorOutput)
	return nil
}

func (a *CallClassifier) Inspect(dependency func(assets.Reference), local func(string), result func(*flows.ResultInfo)) {
	dependency(a.Model)
	local(a.OutputLocal)
}
