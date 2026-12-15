package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/nyaruka/gocommon/dates"
	"github.com/nyaruka/gocommon/i18n"
	"github.com/nyaruka/gocommon/jsonx"
	"github.com/nyaruka/gocommon/stringsx"
	"github.com/nyaruka/gocommon/uuids"
	"github.com/nyaruka/goflow/assets"
	"github.com/nyaruka/goflow/core"
	"github.com/nyaruka/goflow/core/events"
	"github.com/nyaruka/goflow/envs"
	"github.com/nyaruka/goflow/excellent"
	"github.com/nyaruka/goflow/excellent/types"
	"github.com/nyaruka/goflow/flows"
	"github.com/nyaruka/goflow/utils"
)

const (
	persistWebhookBytesLimit = 10_000 // max bytes of webhook response we will persist in a run
)

type run struct {
	uuid    core.RunUUID
	session *session

	flow    flows.Flow
	flowRef *assets.FlowReference

	parent   *run
	locals   *flows.Locals
	results  flows.Results
	path     Path
	hadInput bool
	status   core.RunStatus
	webhook  *flows.WebhookCall

	createdOn  time.Time
	modifiedOn time.Time
	exitedOn   *time.Time

	legacyExtra *legacyExtra
}

func newRun(session *session, flow flows.Flow, parent *run) *run {
	now := dates.Now()
	r := &run{
		uuid:       core.NewRunUUID(),
		session:    session,
		flow:       flow,
		flowRef:    flow.Reference(true),
		parent:     parent,
		locals:     flows.NewLocals(),
		results:    flows.NewResults(),
		status:     core.RunStatusActive,
		createdOn:  now,
		modifiedOn: now,
	}

	r.legacyExtra = newLegacyExtra(r)

	return r
}

func (r *run) UUID() core.RunUUID     { return r.uuid }
func (r *run) Session() flows.Session { return r.session }

func (r *run) Flow() flows.Flow                     { return r.flow }
func (r *run) FlowReference() *assets.FlowReference { return r.flowRef }
func (r *run) Contact() *core.Contact               { return r.session.Contact() }
func (r *run) HadInput() bool                       { return r.hadInput }

func (r *run) Locals() *flows.Locals  { return r.locals }
func (r *run) Results() flows.Results { return r.results }
func (r *run) SetResult(result *core.Result) (*core.Result, bool) {
	// truncate value if necessary
	result.Value = stringsx.Truncate(result.Value, r.session.Engine().Options().MaxResultChars)

	r.modifiedOn = dates.Now()
	r.legacyExtra.addResult(result)

	return r.results.Save(result)
}

func (r *run) Exit(status core.RunStatus) {
	now := dates.Now()

	r.status = status
	r.exitedOn = &now
	r.modifiedOn = now
}
func (r *run) Status() core.RunStatus { return r.status }
func (r *run) setStatus(status core.RunStatus) {
	r.status = status
	r.modifiedOn = dates.Now()
}

func (r *run) Webhook() *flows.WebhookCall { return r.webhook }
func (r *run) SetWebhook(call *flows.WebhookCall) {
	r.webhook = call
}

// Parent returns either the same session parent or if this session was triggered from a trigger_flow action
// in another session, that run
func (r *run) Parent() flows.RunSummary {
	if r.parent == nil {
		return r.session.ParentRun()
	}
	return r.parent
}

func (r *run) Ancestors() []flows.Run {
	ancestors := make([]flows.Run, 0)
	for pr := r.parent; pr != nil; pr = pr.parent {
		ancestors = append(ancestors, pr)
	}
	return ancestors
}

func (r *run) recordInput() {
	if !r.hadInput {
		r.modifiedOn = dates.Now()
	}
	r.hadInput = true
}

func (r *run) Path() []flows.Step { return r.path }
func (r *run) CreateStep(node flows.Node) flows.Step {
	now := dates.Now()
	step := NewStep(r, node, now)
	r.path = append(r.path, step)
	r.modifiedOn = now
	return step
}

func (r *run) PathLocation() (flows.Step, flows.Node, error) {
	if len(r.Path()) == 0 {
		return nil, nil, fmt.Errorf("run has no location as path is empty")
	}

	step := r.Path()[len(r.Path())-1]

	// check that we still have a node for this step
	var node flows.Node
	if r.Flow() != nil {
		node = r.Flow().GetNode(step.NodeUUID())
	}
	if node == nil {
		return nil, nil, fmt.Errorf("run is located at a flow node that no longer exists")
	}

	return step, node, nil
}

func (r *run) CreatedOn() time.Time  { return r.createdOn }
func (r *run) ModifiedOn() time.Time { return r.modifiedOn }
func (r *run) ExitedOn() *time.Time  { return r.exitedOn }

// RootContext returns the root context for expression evaluation
//
//	contact:contact -> the contact
//	fields:fields -> the custom field values of the contact
//	urns:urns -> the URN values of the contact
//	locals:locals -> the current run local variables
//	results:results -> the current run results
//	input:input -> the current input from the contact
//	run:run -> the current run
//	child:related_run -> the last child run
//	parent:related_run -> the parent of the run
//	ticket:ticket -> the open ticket for the contact
//	webhook:webhook -> the result of the last webhook or resthook call
//	node:node -> the current node
//	globals:globals -> the global values
//	trigger:trigger -> the trigger that started this session
//	resume:resume -> the current resume that continued this session
//
// @context root
func (r *run) RootContext(env envs.Environment) map[string]types.XValue {
	var urns, fields, ticket, node types.XValue
	if r.Contact() != nil {
		urns = core.ContextFunc(env, r.Contact().URNs().MapContext)
		fields = core.Context(env, r.Contact().Fields())

		if t := r.Contact().Tickets().Active(); t != nil {
			ticket = core.Context(env, t)
		}
	}

	var child, parent *relatedRunContext
	if c := r.session.findCurrentChild(r); c != nil {
		child = newRelatedRunContext(c)
	}
	if r.Parent() != nil {
		parent = newRelatedRunContext(r.Parent())
	}

	if _, n, _ := r.PathLocation(); n != nil {
		node = core.ContextFunc(env, func(envs.Environment) map[string]types.XValue { return r.nodeContext(n) })
	}

	return map[string]types.XValue{
		// the available runs
		"run":    core.Context(env, r),
		"child":  core.Context(env, child),
		"parent": core.Context(env, parent),

		// shortcuts to things on the current run or contact
		"contact": core.Context(env, r.Contact()),
		"locals":  core.Context(env, r.Locals()),
		"results": core.Context(env, r.Results()),
		"urns":    urns,
		"fields":  fields,
		"ticket":  ticket,

		// other
		"trigger":      core.Context(env, r.Session().Trigger()),
		"resume":       core.Context(env, r.Session().CurrentResume()),
		"input":        core.Context(env, r.Session().Input()),
		"globals":      core.Context(env, r.Session().Assets().Globals()),
		"webhook":      core.Context(env, r.webhook),
		"node":         node,
		"legacy_extra": r.legacyExtra.ToXValue(env),
	}
}

// Context returns the properties available in expressions
//
//	__default__:text -> the contact name and flow UUID
//	uuid:text -> the UUID of the run
//	contact:contact -> the contact of the run
//	flow:flow -> the flow of the run
//	status:text -> the status of the run
//	locals:locals -> the local variables of the run
//	results:results -> the results saved by the run
//	created_on:datetime -> the creation date of the run
//	exited_on:datetime -> the exit date of the run
//
// @context run
func (r *run) Context(env envs.Environment) map[string]types.XValue {
	var exitedOn types.XValue
	if r.exitedOn != nil {
		exitedOn = types.NewXDateTime(*r.exitedOn)
	}

	return map[string]types.XValue{
		"__default__": types.NewXText(FormatRunSummary(env, r)),
		"uuid":        types.NewXText(string(r.UUID())),
		"contact":     core.Context(env, r.Contact()),
		"flow":        core.Context(env, r.Flow()),
		"status":      types.NewXText(string(r.Status())),
		"locals":      core.Context(env, r.Locals()),
		"results":     core.Context(env, r.Results()),
		"path":        r.path.ToXValue(env),
		"created_on":  types.NewXDateTime(r.CreatedOn()),
		"exited_on":   exitedOn,
	}
}

// returns the context representation of the given node
//
//	uuid:text -> the UUID of the node
//	categories:[]text -> the category names of the node
//	visit_count:number -> the count of visits to the node in this run
//
// @context node
func (r *run) nodeContext(node flows.Node) map[string]types.XValue {
	visitCount := 0
	for _, s := range r.path {
		if s.NodeUUID() == node.UUID() {
			visitCount++
		}
	}

	var categories []types.XValue
	if node.Router() != nil {
		categories = make([]types.XValue, len(node.Router().Categories()))
		for i, c := range node.Router().Categories() {
			categories[i] = types.NewXText(c.Name())
		}
	}

	return map[string]types.XValue{
		"uuid":        types.NewXText(string(node.UUID())),
		"categories":  types.NewXArray(categories...),
		"visit_count": types.NewXNumberFromInt(visitCount),
	}
}

// EvaluateTemplateValue evaluates the given template in the context of this run
func (r *run) EvaluateTemplateValue(ctx context.Context, template string, log events.EventLogger) (types.XValue, bool) {
	// most templates are plain text, e.g. router case arguments, and those don't need a context to evaluate against
	if !excellent.MightHaveExpressions(template) {
		return types.NewXText(strings.TrimSpace(template)), true
	}

	root := types.NewXObject(r.RootContext(r.session.MergedEnvironment()))

	value, warnings, err := r.session.Engine().Evaluator().TemplateValue(ctx, r.session.MergedEnvironment(), root, template)
	if err != nil {
		r.errorToEvents(err, log)
	}
	for _, w := range warnings {
		// currently the only warnings the evaluator produces are deprecated context usages
		log(events.NewWarning(w, events.WarningCodeDeprecatedContext))
	}
	return value, err == nil
}

// EvaluateTemplateText evaluates the given template as text in the context of this run
func (r *run) EvaluateTemplateText(ctx context.Context, template string, escaping excellent.Escaping, truncate bool, log events.EventLogger) (string, bool) {
	value, ok := template, true

	// as above, plain text is its own value - and escaping only applies to what expressions evaluate to
	if excellent.MightHaveExpressions(template) {
		root := types.NewXObject(r.RootContext(r.session.MergedEnvironment()))

		var warnings []string
		var err error
		value, warnings, err = r.session.Engine().Evaluator().Template(ctx, r.session.MergedEnvironment(), root, template, escaping)
		if err != nil {
			r.errorToEvents(err, log)
		}
		for _, w := range warnings {
			// currently the only warnings the evaluator produces are deprecated context usages
			log(events.NewWarning(w, events.WarningCodeDeprecatedContext))
		}
		ok = err == nil
	}

	if truncate {
		value = stringsx.TruncateEllipsis(value, r.Session().Engine().Options().MaxTemplateChars)
	}
	return value, ok
}

func (r *run) errorToEvents(err error, log events.EventLogger) {
	var tplErrs *excellent.TemplateErrors
	if errors.As(err, &tplErrs) {
		for _, terr := range tplErrs.Errors {
			code := events.ErrorCodeExpression
			if errors.Is(terr.Err, types.ErrTooComplex) {
				code = events.ErrorCodeExpressionTooComplex
			}
			log(events.NewError(fmt.Sprintf("Error evaluating expression: %s", terr.Err), code, "expression", terr.Expression))
		}
	} else {
		log(events.NewRawError(err))
	}
}

// EvaluateTemplate is a convenience function for evaluating as text with truncating but no escaping
func (r *run) EvaluateTemplate(ctx context.Context, template string, log events.EventLogger) (string, bool) {
	return r.EvaluateTemplateText(ctx, template, nil, true, log)
}

// get the ordered list of languages to be used for localization in this run
func (r *run) getLanguages() []i18n.Language {
	languages := make([]i18n.Language, 0, 3)

	// if contact has an allowed language, it takes priority
	contactLanguage := r.session.MergedEnvironment().DefaultLanguage()
	if contactLanguage != i18n.NilLanguage {
		languages = append(languages, contactLanguage)
	}

	// next we include the default language if it's different to the contact language
	defaultLanguage := r.session.Environment().DefaultLanguage()
	if defaultLanguage != i18n.NilLanguage && defaultLanguage != contactLanguage {
		languages = append(languages, defaultLanguage)
	}

	// finally we include the flow native language if it isn't an allowed language - because it's the only
	// one guaranteed to have translations
	return append(languages, r.flow.Language())
}

// GetText is a convenience version of GetTextArray for a single text values
func (r *run) GetText(uuid uuids.UUID, key string, native string) (string, i18n.Language) {
	textArray, lang := r.GetTextArray(uuid, key, []string{native}, nil)
	return textArray[0], lang
}

// GetTextArray returns the localized value for the given flow definition value
func (r *run) GetTextArray(uuid uuids.UUID, key string, native []string, languages []i18n.Language) ([]string, i18n.Language) {
	nativeLang := r.Flow().Language()

	// if a preferred language list wasn't provided, default to the run preferred languages
	if languages == nil {
		languages = r.getLanguages()
	}

	for _, lang := range languages {
		if lang == nativeLang {
			return native, nativeLang
		}

		if translated := r.Flow().Localization().GetItemTranslation(lang, uuid, key); len(translated) > 0 {
			return translated, lang
		}
	}

	return native, nativeLang
}

func (r *run) Snapshot() flows.RunSummary {
	return newRunSummaryFromRun(r)
}

var _ flows.RunSummary = (*run)(nil)

//------------------------------------------------------------------------------------------
// JSON Encoding / Decoding
//------------------------------------------------------------------------------------------

type runEnvelope struct {
	UUID       core.RunUUID          `json:"uuid"                  validate:"required,uuid"`
	Flow       *assets.FlowReference `json:"flow"                  validate:"required"`
	Path       []*step               `json:"path,omitempty"        validate:"dive"`
	Locals     *flows.Locals         `json:"locals,omitzero"`
	Results    flows.Results         `json:"results,omitempty"     validate:"omitempty,dive"`
	Status     core.RunStatus        `json:"status"                validate:"required"`
	HadInput   bool                  `json:"had_input,omitzero"`
	ParentUUID core.RunUUID          `json:"parent_uuid,omitempty" validate:"omitempty,uuid"`
	Webhook    *flows.WebhookCall    `json:"webhook,omitempty"`

	CreatedOn  time.Time  `json:"created_on"  validate:"required"`
	ModifiedOn time.Time  `json:"modified_on" validate:"required"`
	ExitedOn   *time.Time `json:"exited_on"`
}

// decodes a run from the passed in JSON
func readRun(s *session, data []byte, missing assets.MissingCallback) (*run, error) {
	e := &runEnvelope{}
	var err error

	if err = utils.UnmarshalAndValidate(data, e); err != nil {
		return nil, fmt.Errorf("unable to read run: %w", err)
	}

	r := &run{
		session:    s,
		uuid:       e.UUID,
		flowRef:    e.Flow,
		status:     e.Status,
		hadInput:   e.HadInput,
		webhook:    e.Webhook,
		createdOn:  e.CreatedOn,
		modifiedOn: e.ModifiedOn,
		exitedOn:   e.ExitedOn,
	}

	// lookup actual flow
	if r.flow, err = s.Assets().Flows().Get(e.Flow.UUID); err != nil {
		missing(e.Flow, err)
	}

	// lookup parent run
	if e.ParentUUID != "" {
		if r.parent, err = s.getRun(e.ParentUUID); err != nil {
			return nil, err
		}
	}

	if e.Locals != nil {
		r.locals = e.Locals
	} else {
		r.locals = flows.NewLocals()
	}
	if e.Results != nil {
		r.results = e.Results
	} else {
		r.results = flows.NewResults()
	}

	// read in our path
	r.path = make([]flows.Step, len(e.Path))
	for i, step := range e.Path {
		step.run = r
		r.path[i] = step
	}

	r.legacyExtra = newLegacyExtra(r)

	return r, nil
}

// MarshalJSON marshals this flow run into JSON
func (r *run) MarshalJSON() ([]byte, error) {
	e := &runEnvelope{
		UUID:       r.uuid,
		Flow:       r.flowRef,
		Locals:     r.locals,
		Results:    r.results,
		Status:     r.status,
		HadInput:   r.hadInput,
		CreatedOn:  r.createdOn,
		ModifiedOn: r.modifiedOn,
		ExitedOn:   r.exitedOn,
	}

	if r.webhook != nil && len(r.webhook.ResponseJSON) <= persistWebhookBytesLimit {
		e.Webhook = r.webhook
	}

	if r.parent != nil {
		e.ParentUUID = r.parent.UUID()
	}

	e.Path = make([]*step, len(r.path))
	for i, s := range r.path {
		e.Path[i] = s.(*step)
	}

	return jsonx.Marshal(e)
}
