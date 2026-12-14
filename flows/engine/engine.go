package engine

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"text/template"

	"github.com/nyaruka/gocommon/dates"
	"github.com/nyaruka/gocommon/urns"
	"github.com/nyaruka/goflow/assets"
	"github.com/nyaruka/goflow/core"
	"github.com/nyaruka/goflow/envs"
	"github.com/nyaruka/goflow/excellent"
	"github.com/nyaruka/goflow/flows"
)

// an instance of the engine
type engine struct {
	evaluator  *excellent.Evaluator
	services   *services
	httpClient *http.Client
	options    *flows.EngineOptions
}

// NewSession creates a new session
func (e *engine) NewSession(ctx context.Context, sa flows.SessionAssets, env envs.Environment, contact *core.Contact, trigger flows.Trigger, call *core.Call) (flows.Session, flows.Sprint, error) {
	// try to load the flow
	flow, err := sa.Flows().Get(trigger.Flow().UUID)
	if err != nil {
		return nil, nil, fmt.Errorf("unable to load %s: %w", trigger.Flow(), err)
	}

	if flow.Type() == flows.FlowTypeVoice && call == nil {
		return nil, nil, errors.New("unable to trigger voice flow without call")
	}

	s := &session{
		uuid:       core.NewSessionUUID(),
		type_:      flow.Type(),
		createdOn:  dates.Now(),
		env:        env,
		engine:     e,
		assets:     sa,
		contact:    contact,
		trigger:    trigger,
		status:     flows.SessionStatusActive,
		batchStart: trigger.Batch(),
		runsByUUID: make(map[core.RunUUID]*run),
		call:       call,
	}

	sprint, err := s.start(ctx, trigger, flow)

	return s, sprint, err
}

// ReadSession reads an existing session
func (e *engine) ReadSession(sa flows.SessionAssets, data []byte, env envs.Environment, contact *core.Contact, call *core.Call, missing assets.MissingCallback) (flows.Session, error) {
	return readSession(e, sa, data, env, contact, call, missing)
}

func (e *engine) Evaluator() *excellent.Evaluator { return e.evaluator }
func (e *engine) Services() flows.Services        { return e.services }
func (e *engine) HTTPClient() *http.Client        { return e.httpClient }
func (e *engine) Options() *flows.EngineOptions   { return e.options }

var _ flows.Engine = (*engine)(nil)

// by default we allow all messages to be sendable
func defaultCheckSendable(context.Context, flows.SessionAssets, *core.Contact, *core.MsgContent) (core.UnsendableReason, error) {
	return "", nil
}

// by default we allow claiming of any URN
func defaultClaimURN(context.Context, flows.SessionAssets, *core.Contact, urns.URN) (bool, error) {
	return true, nil
}

//------------------------------------------------------------------------------------------
// Builder
//------------------------------------------------------------------------------------------

// Builder is a builder for engine configs
type Builder struct {
	eng *engine
}

// NewBuilder creates a new engine builder
func NewBuilder() *Builder {
	return &Builder{
		eng: &engine{
			evaluator:  excellent.NewEvaluator(excellent.DefaultEvaluationBudget),
			services:   newEmptyServices(),
			httpClient: http.DefaultClient,
			options: &flows.EngineOptions{
				MaxStepsPerSprint:    100,
				MaxSprintsPerSession: 500,
				MaxRunsPerSession:    500,
				MaxTemplateChars:     10000,
				MaxNameChars:         128,
				MaxFieldChars:        640,
				MaxResultChars:       640,
				MaxRequestBytes:      256 * 1024,
				MaxResponseBytes:     256 * 1024,
				LLMPrompts:           make(map[string]*template.Template),
				CheckSendable:        defaultCheckSendable,
				ClaimURN:             defaultClaimURN,
			},
		},
	}
}

// WithHTTPClient sets the HTTP client made available to services such as webhooks. The client's transport can be
// configured with tracing, mocking or access control as needed (see github.com/nyaruka/gocommon/httpx).
func (b *Builder) WithHTTPClient(client *http.Client) *Builder {
	b.eng.httpClient = client
	return b
}

// WithEvaluationBudget sets the cost budget for a single expression evaluation (see excellent.NewEvaluator)
func (b *Builder) WithEvaluationBudget(budget int) *Builder {
	b.eng.evaluator = excellent.NewEvaluator(budget)
	return b
}

// WithEmailServiceFactory sets the email service factory
func (b *Builder) WithEmailServiceFactory(f EmailServiceFactory) *Builder {
	b.eng.services.email = f
	return b
}

// WithWebhookServiceFactory sets the webhook service factory
func (b *Builder) WithWebhookServiceFactory(f WebhookServiceFactory) *Builder {
	b.eng.services.webhook = f
	return b
}

// WithModelServiceFactory sets the model service factory
func (b *Builder) WithModelServiceFactory(f ModelServiceFactory) *Builder {
	b.eng.services.model = f
	return b
}

// WithAirtimeServiceFactory sets the airtime service factory
func (b *Builder) WithAirtimeServiceFactory(f AirtimeServiceFactory) *Builder {
	b.eng.services.airtime = f
	return b
}

// WithServiceRequestor sets what makes service requests, in place of the engine making them with its own services
func (b *Builder) WithServiceRequestor(r ServiceRequestor) *Builder {
	b.eng.services.requestor = r
	return b
}

// WithSuspendRequest sets what decides whether a session is suspended at a service request, leaving it for the caller
// to make
func (b *Builder) WithSuspendRequest(fn flows.SuspendRequestCallback) *Builder {
	b.eng.options.SuspendRequest = fn
	return b
}

// WithMaxStepsPerSprint sets the maximum number of steps allowed in a single sprint
func (b *Builder) WithMaxStepsPerSprint(max int) *Builder {
	b.eng.options.MaxStepsPerSprint = max
	return b
}

// WithMaxSprintsPerSession sets the maximum number of resumes allowed in a single session
func (b *Builder) WithMaxSprintsPerSession(max int) *Builder {
	b.eng.options.MaxSprintsPerSession = max
	return b
}

// WithMaxRunsPerSession sets the maximum number of runs allowed in a single session
func (b *Builder) WithMaxRunsPerSession(max int) *Builder {
	b.eng.options.MaxRunsPerSession = max
	return b
}

// WithMaxTemplateChars sets the maximum number of characters allowed from an evaluated template
func (b *Builder) WithMaxTemplateChars(max int) *Builder {
	b.eng.options.MaxTemplateChars = max
	return b
}

// WithMaxNameChars sets the maximum number of characters allowed in a contact name
func (b *Builder) WithMaxNameChars(max int) *Builder {
	b.eng.options.MaxNameChars = max
	return b
}

// WithMaxFieldChars sets the maximum number of characters allowed in a contact field value
func (b *Builder) WithMaxFieldChars(max int) *Builder {
	b.eng.options.MaxFieldChars = max
	return b
}

// WithMaxResultChars sets the maximum number of characters allowed in a result value
func (b *Builder) WithMaxResultChars(max int) *Builder {
	b.eng.options.MaxResultChars = max
	return b
}

// WithWebhookLimits sets the maximum sizes in bytes of the request and response of a webhook call. A value of
// zero means no limit.
func (b *Builder) WithWebhookLimits(maxRequestBytes, maxResponseBytes int) *Builder {
	b.eng.options.MaxRequestBytes = maxRequestBytes
	b.eng.options.MaxResponseBytes = maxResponseBytes
	return b
}

// WithLLMPrompts sets the LLM prompts to use with LLM services
func (b *Builder) WithLLMPrompts(prompts map[string]*template.Template) *Builder {
	b.eng.options.LLMPrompts = prompts
	return b
}

// WithCheckSendable sets the function to use to determine if a message is sendable
func (b *Builder) WithCheckSendable(fn flows.CheckSendableCallback) *Builder {
	b.eng.options.CheckSendable = fn
	return b
}

// WithClaimURN sets the function to use to claim a URN
func (b *Builder) WithClaimURN(fn flows.ClaimURNCallback) *Builder {
	b.eng.options.ClaimURN = fn
	return b
}

// Build returns the final engine
func (b *Builder) Build() flows.Engine {
	// make the engine available to service factories so they can access its HTTP client and options
	b.eng.services.engine = b.eng
	return b.eng
}
