package actions

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/nyaruka/gocommon/dates"
	"github.com/nyaruka/gocommon/i18n"
	"github.com/nyaruka/gocommon/stringsx"
	"github.com/nyaruka/gocommon/urns"
	"github.com/nyaruka/gocommon/uuids"
	"github.com/nyaruka/goflow/assets"
	"github.com/nyaruka/goflow/contactql"
	"github.com/nyaruka/goflow/core"
	"github.com/nyaruka/goflow/core/events"
	"github.com/nyaruka/goflow/flows"
	"github.com/nyaruka/goflow/flows/modifiers"
	"github.com/nyaruka/goflow/flows/requests"
	"github.com/nyaruka/goflow/utils"
)

// max number of bytes to be saved to extra on a result
const resultExtraMaxBytes = 10000

// common category names
const (
	CategorySuccess = "Success"
	CategoryFailure = "Failure"
)

var webhookCategories = []string{CategorySuccess, CategoryFailure}
var webhookStatusCategories = map[core.CallStatus]string{
	core.CallStatusSuccess:         CategorySuccess,
	core.CallStatusResponseError:   CategoryFailure,
	core.CallStatusConnectionError: CategoryFailure,
	core.CallStatusSubscriberGone:  CategoryFailure,
}

var registeredTypes = map[string](func() flows.Action){}

// registers a new type of action
func registerType(name string, initFunc func() flows.Action) {
	registeredTypes[name] = initFunc
}

// RegisteredTypes gets the registered types of action
func RegisteredTypes() map[string](func() flows.Action) {
	return registeredTypes
}

var uuidRegex = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// the base of all action types
type baseAction struct {
	Type_ string           `json:"type" validate:"required"`
	UUID_ flows.ActionUUID `json:"uuid" validate:"required,uuid"`
}

// creates a new base action
func newBaseAction(typeName string, uuid flows.ActionUUID) baseAction {
	return baseAction{Type_: typeName, UUID_: uuid}
}

// Type returns the type of this action
func (a *baseAction) Type() string { return a.Type_ }

// UUID returns the UUID of the action
func (a *baseAction) UUID() flows.ActionUUID { return a.UUID_ }

// Validate validates our action is valid
func (a *baseAction) Validate() error { return nil }

func (a *baseAction) Inspect(dependency func(assets.Reference), local func(string), result func(*flows.ResultInfo)) {
	// nothing to declare
}

// creates the error event for the given error from a service
func serviceErrorEvent(e *flows.ServiceError) *events.Error {
	evt := events.NewError(e.Text, e.Code)
	evt.Extra = e.Extra
	return evt
}

// executes an action which calls a service, by doing its request with the engine's own services
func executeServiceCaller(ctx context.Context, a flows.ServiceCaller, run flows.Run, step flows.Step, log events.EventLogger) error {
	request, err := a.PrepareRequest(ctx, run, step, log)
	if err != nil || request == nil {
		return err
	}

	response := run.Session().Engine().Services().Do(ctx, run.Session().Assets(), request)

	// requests will be stored and done somewhere else, so until they are, every request and response goes through
	// JSON here to prove that real ones can be - if one can't, the error is logged and the originals are used
	readRequest, readResponse, err := roundTripRequest(request, response)
	if err != nil {
		log(events.NewError(fmt.Sprintf("Unable to round trip %s request: %s", request.Type(), err), ""))
	} else {
		request, response = readRequest, readResponse
	}

	return a.CompleteRequest(ctx, run, step, request, response, log)
}

// writes the given request and its response as JSON and reads them back
func roundTripRequest(request flows.ServiceRequest, response *flows.ServiceResponse) (flows.ServiceRequest, *flows.ServiceResponse, error) {
	requestJSON, err := json.Marshal(request)
	if err != nil {
		return nil, nil, fmt.Errorf("error writing request: %w", err)
	}
	responseJSON, err := json.Marshal(response)
	if err != nil {
		return nil, nil, fmt.Errorf("error writing response: %w", err)
	}

	readRequest, err := requests.Read(requestJSON)
	if err != nil {
		return nil, nil, fmt.Errorf("error reading request: %w", err)
	}
	readResponse, err := requests.ReadResponse(readRequest, responseJSON)
	if err != nil {
		return nil, nil, fmt.Errorf("error reading response: %w", err)
	}

	return readRequest, readResponse, nil
}

// LocalizationUUID gets the UUID which identifies this object for localization
func (a *baseAction) LocalizationUUID() uuids.UUID { return uuids.UUID(a.UUID_) }

// helper function for actions that send a message (text + attachments) that must be localized and evalulated
func (a *baseAction) evaluateMessage(ctx context.Context, run flows.Run, languages []i18n.Language, actionText string, actionAttachments []string, actionQuickReplies []string, log events.EventLogger) (*core.MsgContent, i18n.Language) {
	// localize and evaluate the message text
	localizedText, txtLang := run.GetTextArray(uuids.UUID(a.UUID()), "text", []string{actionText}, languages)
	evaluatedText, _ := run.EvaluateTemplate(ctx, localizedText[0], log)

	// localize and evaluate the message attachments
	translatedAttachments, attLang := run.GetTextArray(uuids.UUID(a.UUID()), "attachments", actionAttachments, languages)
	evaluatedAttachments := make([]utils.Attachment, 0, len(translatedAttachments))
	for _, a := range translatedAttachments {
		evaluatedAttachment, _ := run.EvaluateTemplate(ctx, a, log)
		evaluatedAttachment = strings.TrimSpace(evaluatedAttachment)
		if !utils.IsValidAttachment(evaluatedAttachment) {
			log(events.NewError("Attachment evaluated to invalid value and will be ignored", ""))
			continue
		}
		if len(evaluatedAttachment) > core.MaxAttachmentLength {
			log(events.NewError(fmt.Sprintf("Evaluated attachment is longer than the %d limit and will be ignored", core.MaxAttachmentLength), ""))
			continue
		}
		evaluatedAttachments = append(evaluatedAttachments, utils.Attachment(evaluatedAttachment))
	}

	// localize and evaluate the quick replies
	translatedQuickReplies, qrsLang := run.GetTextArray(uuids.UUID(a.UUID()), "quick_replies", actionQuickReplies, languages)
	evaluatedQuickReplies := make([]core.QuickReply, 0, len(translatedQuickReplies))
	for _, qr := range translatedQuickReplies {
		evaluatedQuickReply, _ := run.EvaluateTemplate(ctx, qr, log)
		if evaluatedQuickReply == "" {
			log(events.NewError("Quick reply evaluated to empty string and will be ignored", ""))
			continue
		}

		var quickReply core.QuickReply
		_ = quickReply.UnmarshalText([]byte(evaluatedQuickReply))
		quickReply.Text = stringsx.TruncateEllipsis(quickReply.Text, core.MaxQuickReplyTextLength)
		quickReply.Extra = stringsx.TruncateEllipsis(quickReply.Extra, core.MaxQuickReplyExtraLength)

		evaluatedQuickReplies = append(evaluatedQuickReplies, quickReply)
	}

	// although it's possible for the different parts of the message to have different languages, we want to resolve
	// a single language based on what the user actually provided for this message
	var lang i18n.Language
	if localizedText[0] != "" {
		lang = txtLang
	} else if len(translatedAttachments) > 0 {
		lang = attLang
	} else if len(translatedQuickReplies) > 0 {
		lang = qrsLang
	}

	return &core.MsgContent{Text: evaluatedText, Attachments: evaluatedAttachments, QuickReplies: evaluatedQuickReplies}, lang
}

// helper to save a run result and log it as an event
func (a *baseAction) saveResult(run flows.Run, step flows.Step, name, value, category, categoryLocalized string, input string, extra []byte, log events.EventLogger) {
	result := core.NewResult(name, value, category, categoryLocalized, step.NodeUUID(), input, extra, dates.Now())
	prev, changed := run.SetResult(result)
	if changed {
		log(events.NewRunResultChanged(result, prev))
	}
}

// helper to save a run result based on a webhook call and log it as an event.. new webhook nodes don't use this
func (a *baseAction) saveLegacyWebhookResult(run flows.Run, step flows.Step, name string, call *flows.WebhookCall, status core.CallStatus, log events.EventLogger) {
	input := fmt.Sprintf("%s %s", call.Method, call.URL)
	value := strconv.Itoa(call.ResponseStatus)
	category := webhookStatusCategories[status]

	var extra []byte
	if len(call.ResponseJSON) > 0 && len(call.ResponseJSON) < resultExtraMaxBytes {
		extra = call.ResponseJSON
	}

	a.saveResult(run, step, name, value, category, "", input, extra, log)
}

// helper to apply a contact modifier
func (a *baseAction) applyModifier(ctx context.Context, run flows.Run, mod flows.Modifier, log events.EventLogger) (bool, error) {
	s := run.Session()
	return modifiers.Apply(ctx, s.Engine(), s.MergedEnvironment(), s.Assets(), run.Contact(), mod, log)
}

// helper to log a failure
func (a *baseAction) fail(run flows.Run, err string, log events.EventLogger) {
	run.Exit(core.RunStatusFailed)
	log(events.NewFailure(err))
	log(events.NewRunEnded(run.UUID(), run.FlowReference(), core.RunStatusFailed))
}

// utility struct which sets the allowed flow types to any
type universalAction struct{}

// AllowedFlowTypes returns the flow types which this action is allowed to occur in
func (a *universalAction) AllowedFlowTypes() []flows.FlowType {
	return []flows.FlowType{flows.FlowTypeMessaging, flows.FlowTypeMessagingBackground, flows.FlowTypeMessagingOffline, flows.FlowTypeVoice}
}

// utility struct which sets the allowed flow types to non-background
type interactiveAction struct{}

// AllowedFlowTypes returns the flow types which this action is allowed to occur in
func (a *interactiveAction) AllowedFlowTypes() []flows.FlowType {
	return []flows.FlowType{flows.FlowTypeMessaging, flows.FlowTypeMessagingOffline, flows.FlowTypeVoice}
}

// utility struct which sets the allowed flow types to any which run online
type onlineAction struct{}

// AllowedFlowTypes returns the flow types which this action is allowed to occur in
func (a *onlineAction) AllowedFlowTypes() []flows.FlowType {
	return []flows.FlowType{flows.FlowTypeMessaging, flows.FlowTypeMessagingBackground, flows.FlowTypeVoice}
}

// utility struct which sets the allowed flow types to just voice
type voiceAction struct{}

// AllowedFlowTypes returns the flow types which this action is allowed to occur in
func (a *voiceAction) AllowedFlowTypes() []flows.FlowType {
	return []flows.FlowType{flows.FlowTypeVoice}
}

// utility struct for actions which operate on other contacts
type otherContactsAction struct {
	Groups       []*assets.GroupReference `json:"groups,omitempty" validate:"max=100,dive"`
	Contacts     []*core.ContactReference `json:"contacts,omitempty" validate:"max=100,dive"`
	ContactQuery string                   `json:"contact_query,omitempty" validate:"max=10000" engine:"evaluated"`
	URNs         []urns.URN               `json:"urns,omitempty" validate:"max=100"`
	LegacyVars   []string                 `json:"legacy_vars,omitempty" validate:"max=100,dive,max=1000" engine:"evaluated"`
}

func (a *otherContactsAction) Inspect(dependency func(assets.Reference), local func(string), result func(*flows.ResultInfo)) {
	for _, group := range a.Groups {
		dependency(group)
	}
	for _, contact := range a.Contacts {
		dependency(contact)
	}
}

func (a *otherContactsAction) resolveRecipients(ctx context.Context, run flows.Run, log events.EventLogger) ([]*assets.GroupReference, []*core.ContactReference, string, []urns.URN, error) {
	groupSet := run.Session().Assets().Groups()

	// copy URNs
	urnList := make([]urns.URN, 0, len(a.URNs))
	urnList = append(urnList, a.URNs...)

	// copy contact references
	contactRefs := make([]*core.ContactReference, 0, len(a.Contacts))
	contactRefs = append(contactRefs, a.Contacts...)

	// resolve group references
	groups := resolveGroups(ctx, run, a.Groups, log)
	groupRefs := make([]*assets.GroupReference, 0, len(groups))
	for _, group := range groups {
		groupRefs = append(groupRefs, group.Reference())
	}

	// evaluate the legacy variables
	for _, legacyVar := range a.LegacyVars {
		evaluatedLegacyVar, _ := run.EvaluateTemplate(ctx, legacyVar, log)

		evaluatedLegacyVar = strings.TrimSpace(evaluatedLegacyVar)

		if uuidRegex.MatchString(evaluatedLegacyVar) {
			// if variable evaluates to a UUID, we assume it's a contact UUID
			contactRefs = append(contactRefs, core.NewContactReference(core.ContactUUID(evaluatedLegacyVar), ""))

		} else if groupByName := groupSet.FindByName(evaluatedLegacyVar); groupByName != nil {
			// next up we look for a group with a matching name
			groupRefs = append(groupRefs, groupByName.Reference())
		} else {
			// next up try it as a URN
			urn := urns.URN(evaluatedLegacyVar)
			if urn.Validate() == nil {
				urnList = append(urnList, urn.Normalize())
			} else {
				// if that fails, try to parse as phone number
				parsedTel := utils.ParsePhoneNumber(evaluatedLegacyVar, run.Session().MergedEnvironment().DefaultCountry())
				if parsedTel != "" {
					urn, _ := urns.New(urns.Phone, parsedTel)
					urnList = append(urnList, urn)
				} else {
					log(events.NewError(fmt.Sprintf("'%s' couldn't be resolved to a contact, group or URN", evaluatedLegacyVar), ""))
				}
			}
		}
	}

	// evaluate contact query
	contactQuery, _ := run.EvaluateTemplateText(ctx, a.ContactQuery, contactql.EscapeValue, true, log)
	contactQuery = strings.TrimSpace(contactQuery)

	return groupRefs, contactRefs, contactQuery, urnList, nil
}

// utility struct for actions which create a message
type createMsgAction struct {
	Text              string                    `json:"text"                       validate:"required,max=10000"     engine:"localized,evaluated"`
	Attachments       []string                  `json:"attachments,omitempty"      validate:"max=10,dive,attachment,max=8192" engine:"localized,evaluated"`
	QuickReplies      []string                  `json:"quick_replies,omitempty"    validate:"max=10,dive,max=1000"   engine:"localized,evaluated"`
	Template          *assets.TemplateReference `json:"template,omitempty"`
	TemplateVariables []string                  `json:"template_variables,omitempty" validate:"max=100,dive,max=10000" engine:"evaluated"`
}

func (a *createMsgAction) Inspect(dependency func(assets.Reference), local func(string), result func(*flows.ResultInfo)) {
	if a.Template != nil {
		dependency(a.Template)
	}
}

// helper function for actions that have a set of group references that must be resolved to actual groups
func resolveGroups(ctx context.Context, run flows.Run, references []*assets.GroupReference, log events.EventLogger) []*core.Group {
	groupAssets := run.Session().Assets().Groups()
	groups := make([]*core.Group, 0, len(references))

	for _, ref := range references {
		var group *core.Group

		if ref.Variable() {
			// is an expression that evaluates to an existing group's name
			evaluatedName, ok := run.EvaluateTemplate(ctx, ref.NameMatch, log)
			if ok {

				// look up the set of all groups to see if such a group exists
				group = groupAssets.FindByName(evaluatedName)
				if group == nil {
					log(events.NewError(fmt.Sprintf("No such group with name '%s'", evaluatedName), events.ErrorCodeGroupMissing, "name", evaluatedName))
				}
			}
		} else {
			// group is a fixed group with a UUID
			group = groupAssets.Get(ref.UUID)
			if group == nil {
				log(events.NewDependencyError(ref))
			}
		}

		if group != nil {
			groups = append(groups, group)
		}
	}

	return groups
}

// helper function for actions that have a set of label references that must be resolved to actual labels
func resolveLabels(ctx context.Context, run flows.Run, references []*assets.LabelReference, log events.EventLogger) []*core.Label {
	labelAssets := run.Session().Assets().Labels()
	labels := make([]*core.Label, 0, len(references))

	for _, ref := range references {
		var label *core.Label

		if ref.Variable() {
			// is an expression that evaluates to an existing label's name
			evaluatedName, ok := run.EvaluateTemplate(ctx, ref.NameMatch, log)
			if ok {
				// look up the set of all labels to see if such a label exists
				label = labelAssets.FindByName(evaluatedName)
				if label == nil {
					log(events.NewError(fmt.Sprintf("No such label with name '%s'", evaluatedName), events.ErrorCodeLabelMissing, "name", evaluatedName))
				}
			}
		} else {
			// label is a fixed label with a UUID
			label = labelAssets.Get(ref.UUID)
			if label == nil {
				log(events.NewDependencyError(ref))
			}
		}

		if label != nil {
			labels = append(labels, label)
		}
	}

	return labels
}

// helper function to resolve a user reference to a user
func resolveUser(ctx context.Context, run flows.Run, ref *assets.UserReference, log events.EventLogger) *core.User {
	userAssets := run.Session().Assets().Users()
	var user *core.User

	if ref.Variable() {
		// is an expression that evaluates to an existing user's email
		evaluatedEmail, ok := run.EvaluateTemplate(ctx, ref.EmailMatch, log)
		if ok {
			// look up to see if such a user exists
			user = userAssets.FindByEmail(evaluatedEmail)
			if user == nil {
				log(events.NewError(fmt.Sprintf("No such user with email '%s'", evaluatedEmail), events.ErrorCodeUserMissing, "email", evaluatedEmail))
			}
		}
	} else {
		// user is a fixed user with this UUID
		user = userAssets.Get(ref.UUID)
		if user == nil {
			log(events.NewDependencyError(ref))
		}
	}

	return user
}

func currentLocale(run flows.Run, lang i18n.Language) i18n.Locale {
	return i18n.NewLocale(lang, run.Session().MergedEnvironment().DefaultCountry())
}

//------------------------------------------------------------------------------------------
// JSON Encoding / Decoding
//------------------------------------------------------------------------------------------

// Read reads an action from the given JSON
func Read(data []byte) (flows.Action, error) {
	typeName, err := utils.ReadTypeFromJSON(data)
	if err != nil {
		return nil, err
	}

	f := registeredTypes[typeName]
	if f == nil {
		return nil, fmt.Errorf("unknown type: '%s'", typeName)
	}

	action := f()
	return action, utils.UnmarshalAndValidate(data, action)
}
