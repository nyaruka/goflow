package docs

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/nyaruka/gocommon/jsonx"
	"github.com/nyaruka/goflow/assets"
	"github.com/nyaruka/goflow/assets/static"
	"github.com/nyaruka/goflow/cmd/docgen/completion"
	"github.com/nyaruka/goflow/core/events"
	"github.com/nyaruka/goflow/excellent/functions"
	"github.com/nyaruka/goflow/flows"
	"github.com/nyaruka/goflow/flows/actions"
	"github.com/nyaruka/goflow/flows/resumes"
	"github.com/nyaruka/goflow/flows/triggers"
	"github.com/nyaruka/goflow/test"
	"github.com/nyaruka/goflow/utils"
)

var dynamicContextTypes = []string{"fields", "globals", "locals", "results", "urns"}

// function that can render a single tagged item
type renderFunc func(*strings.Builder, *TaggedItem, flows.Session, flows.Session) error

func init() {
	registerContextFunc(createItemListContextFunc("type", renderExamplesDoc))
	registerContextFunc(createItemListContextFunc("operator", renderExamplesDoc))
	registerContextFunc(createItemListContextFunc("function", renderFunctionDoc))
	registerContextFunc(createItemListContextFunc("asset", renderAssetDoc))
	registerContextFunc(createItemListContextFunc("context", renderContextDoc))
	registerContextFunc(createItemListContextFunc("test", renderFunctionDoc))
	registerContextFunc(createItemListContextFunc("action", renderActionDoc))
	registerContextFunc(createItemListContextFunc("event", renderEventDoc))
	registerContextFunc(createItemListContextFunc("trigger", renderTriggerDoc))
	registerContextFunc(createItemListContextFunc("resume", renderResumeDoc))
	registerContextFunc(createItemListContextFunc("version", renderVersionDoc))
	registerContextFunc(renderRootContext)
}

// creates a context function that renders all tagged items of a given type as a list
func createItemListContextFunc(tag string, renderer renderFunc) ContextFunc {
	return func(items map[string][]*TaggedItem, session flows.Session, voiceSession flows.Session) (map[string]string, error) {
		contextKey := fmt.Sprintf("%sDocs", tag)
		buffer := &strings.Builder{}

		for _, item := range items[tag] {
			if err := renderer(buffer, item, session, voiceSession); err != nil {
				return nil, fmt.Errorf("error rendering %s:%s: %w", item.tagName, item.tagValue, err)
			}
		}

		return map[string]string{contextKey: buffer.String()}, nil
	}
}

func renderAssetDoc(output *strings.Builder, item *TaggedItem, session flows.Session, voiceSession flows.Session) error {
	if len(item.examples) == 0 {
		return fmt.Errorf("no examples found for asset item %s/%s", item.tagValue, item.typeName)
	}

	marshaled, err := jsonx.MarshalPretty(json.RawMessage(strings.Join(item.examples, "\n")))
	if err != nil {
		return fmt.Errorf("unable to marshal example: %w", err)
	}

	// try to load example as part of a static asset source
	var assetSet string
	if item.typeName == "flow" {
		assetSet = fmt.Sprintf(`{"flow": %s}`, string(marshaled))
	} else {
		assetSet = fmt.Sprintf(`{"%ss": [%s]}`, item.tagValue, string(marshaled))
	}

	_, err = static.NewSource([]byte(assetSet))
	if err != nil {
		return fmt.Errorf("unable to load example into asset source: %w", err)
	}

	writeItemDoc(output, item, "objectivec", string(marshaled))
	return nil
}

// renders an item whose examples are expressions, each checked against its expected result
func renderExamplesDoc(output *strings.Builder, item *TaggedItem, session flows.Session, voiceSession flows.Session) error {
	if len(item.examples) == 0 {
		return fmt.Errorf("no examples found for %s %s/%s", item.tagName, item.tagValue, item.typeName)
	}

	for _, ex := range item.examples {
		if err := checkExample(session, ex); err != nil {
			return err
		}
	}

	writeItemDoc(output, item, "objectivec", strings.Join(item.examples, "\n"))
	return nil
}

func renderContextDoc(output *strings.Builder, item *TaggedItem, session flows.Session, voiceSession flows.Session) error {
	// root of context is rendered separately by renderRootContext
	if item.tagValue == "root" {
		return nil
	}

	// examples are actually auto-completion property descriptors
	var defaultProp *completion.Property
	properties := make([]*completion.Property, 0, len(item.examples))
	for _, propDesc := range item.examples {
		prop := completion.ParseProperty(propDesc)
		if prop == nil {
			return fmt.Errorf("invalid format for property description \"%s\"", propDesc)
		}
		if prop.Key == "__default__" {
			defaultProp = prop
		} else {
			properties = append(properties, prop)
		}
	}

	output.WriteString(renderItemTitle(item))

	if defaultProp != nil {
		fmt.Fprintf(output, "Defaults to %s (%s)\n\n", defaultProp.Help, renderPropertyType(defaultProp))
	}

	for _, p := range properties {
		fmt.Fprintf(output, " * `%s` %s (%s)\n", p.Key, p.Help, renderPropertyType(p))
	}
	output.WriteString("\n")
	return nil
}

func renderRootContext(items map[string][]*TaggedItem, session flows.Session, voiceSession flows.Session) (map[string]string, error) {
	var root *TaggedItem
	for _, item := range items["context"] {
		if item.tagValue == "root" {
			root = item
			break
		}
	}

	// examples are actually auto-completion property descriptors
	properties := make([]*completion.Property, 0, len(root.examples))
	for _, propDesc := range root.examples {
		prop := completion.ParseProperty(propDesc)
		if prop == nil {
			return nil, fmt.Errorf("invalid format for property description \"%s\"", propDesc)
		}
		properties = append(properties, prop)
	}

	output := &strings.Builder{}
	for _, p := range properties {
		fmt.Fprintf(output, " * `%s` %s (%s)\n", p.Key, p.Help, renderPropertyType(p))
	}
	output.WriteString("\n")

	return map[string]string{"contextRoot": output.String()}, nil
}

func renderPropertyType(p *completion.Property) string {
	if p.Type == "any" || slices.Contains(dynamicContextTypes, p.Type) {
		return p.Type
	} else if p.Type == "text" || p.Type == "number" || p.Type == "datetime" {
		return fmt.Sprintf("[type:%s]", p.Type)
	}
	return fmt.Sprintf("[context:%s]", p.Type)
}

func renderFunctionDoc(output *strings.Builder, item *TaggedItem, session flows.Session, voiceSession flows.Session) error {
	if _, exists := functions.XFUNCTIONS[item.tagValue]; !exists {
		return fmt.Errorf("docstring function tag %s isn't a registered function", item.tagValue)
	}

	return renderExamplesDoc(output, item, session, voiceSession)
}

func renderEventDoc(output *strings.Builder, item *TaggedItem, session flows.Session, voiceSession flows.Session) error {
	_, exampleJSON, err := readExample(item, events.Read)
	if err != nil {
		return err
	}

	output.WriteString(renderItemTitle(item))
	output.WriteString(strings.Join(item.description, "\n"))

	output.WriteString(`<div class="output_event">`)
	output.WriteString("\n\n")
	writeCodeBlock(output, "json", string(exampleJSON))
	output.WriteString(`</div>`)
	output.WriteString("\n")

	return nil
}

func renderActionDoc(output *strings.Builder, item *TaggedItem, session flows.Session, voiceSession flows.Session) error {
	action, exampleJSON, err := readExample(item, actions.Read)
	if err != nil {
		return err
	}

	// get the events created by this action
	events, err := eventsForAction(action, session, voiceSession)
	if err != nil {
		return fmt.Errorf("error running action: %w", err)
	}

	output.WriteString(renderItemTitle(item))
	output.WriteString(strings.Join(item.description, "\n"))

	output.WriteString(`<div class="input_action"><h3>Action</h3>`)
	output.WriteString("\n\n")
	writeCodeBlock(output, "json", string(exampleJSON))
	output.WriteString(`</div>`)

	output.WriteString(`<div class="output_event"><h3>Event</h3>`)
	output.WriteString("\n\n")
	writeCodeBlock(output, "json", string(events))
	output.WriteString(`</div>`)
	output.WriteString("\n")

	return nil
}

func renderTriggerDoc(output *strings.Builder, item *TaggedItem, session flows.Session, voiceSession flows.Session) error {
	_, exampleJSON, err := readExample(item, func(data []byte) (flows.Trigger, error) {
		return triggers.Read(session.Assets(), data, assets.PanicOnMissing)
	})
	if err != nil {
		return err
	}

	writeItemDoc(output, item, "json", string(exampleJSON))
	return nil
}

func renderResumeDoc(output *strings.Builder, item *TaggedItem, session flows.Session, voiceSession flows.Session) error {
	_, exampleJSON, err := readExample(item, func(data []byte) (flows.Resume, error) {
		return resumes.Read(session.Assets(), data, assets.PanicOnMissing)
	})
	if err != nil {
		return err
	}

	writeItemDoc(output, item, "json", string(exampleJSON))
	return nil
}

func renderVersionDoc(output *strings.Builder, item *TaggedItem, session flows.Session, voiceSession flows.Session) error {
	output.WriteString(renderItemTitle(item))
	output.WriteString(strings.Join(item.description, "\n"))
	output.WriteString("\n")

	return nil
}

func renderItemTitle(item *TaggedItem) string {
	return fmt.Sprintf("<h2 class=\"item_title\"><a name=\"%[1]s:%[2]s\" href=\"#%[1]s:%[2]s\">%[3]s</a></h2>\n\n", item.tagName, item.tagValue, item.tagTitle)
}

// writes an item's title and description followed by a code block
func writeItemDoc(output *strings.Builder, item *TaggedItem, lang, code string) {
	output.WriteString(renderItemTitle(item))
	output.WriteString(strings.Join(item.description, "\n"))
	output.WriteString("\n")
	writeCodeBlock(output, lang, code)
	output.WriteString("\n")
}

func writeCodeBlock(output *strings.Builder, lang, code string) {
	fmt.Fprintf(output, "```%s\n%s\n```\n", lang, code)
}

// reads an item's example with the given reader, validates it, and returns it with its canonical JSON
func readExample[T any](item *TaggedItem, read func([]byte) (T, error)) (T, []byte, error) {
	obj, err := read([]byte(strings.Join(item.examples, "\n")))
	if err != nil {
		return obj, nil, fmt.Errorf("unable to read %s: %w", item.tagName, err)
	}

	if err := utils.Validate(obj); err != nil {
		return obj, nil, fmt.Errorf("unable to validate example: %w", err)
	}

	marshaled, err := jsonx.MarshalPretty(obj)
	if err != nil {
		return obj, nil, fmt.Errorf("unable to marshal example: %w", err)
	}

	return obj, marshaled, nil
}

func checkExample(session flows.Session, line string) error {
	pieces := strings.Split(line, "→")
	if len(pieces) != 2 {
		return fmt.Errorf("unparseable example: %s", line)
	}

	example := strings.TrimSpace(pieces[0])
	expected := strings.Replace(strings.TrimSpace(pieces[1]), `\n`, "\n", -1)
	expected = strings.Replace(expected, `\x20`, " ", -1)

	// evaluate our expression
	log := test.NewEventLog()
	val, ok := session.Runs()[0].EvaluateTemplate(context.Background(), example, log.Log)

	if expected == "ERROR" {
		if ok {
			return fmt.Errorf("expected example '%s' to error but it didn't", strconv.Quote(example))
		}
	} else {
		if !ok {
			return fmt.Errorf("unexpected error from example '%s': %s", strconv.Quote(example), log.Error())
		}
		if val != expected {
			return fmt.Errorf("expected %s from example: %s, but got %s", strconv.Quote(expected), strconv.Quote(example), strconv.Quote(val))
		}
	}

	return nil
}

func eventsForAction(action flows.Action, msgSession flows.Session, voiceSession flows.Session) ([]byte, error) {
	voiceAction := len(action.AllowedFlowTypes()) == 1 && action.AllowedFlowTypes()[0] == flows.FlowTypeVoice
	session := msgSession
	if voiceAction {
		session = voiceSession
	}

	// marshal/unmarshal session as way to clone it so every action starts with the same session
	sessionJSON, err := jsonx.Marshal(session)
	if err != nil {
		return nil, err
	}
	session, err = session.Engine().ReadSession(session.Assets(), sessionJSON, session.Environment(), session.Contact(), session.Call(), assets.PanicOnMissing)
	if err != nil {
		return nil, err
	}

	run := session.Runs()[0]
	step := run.Path()[len(run.Path())-1]

	eventList := make([]events.Event, 0)
	eventLog := func(e events.Event) {
		e.SetStep(&events.Step{Flow: run.FlowReference(), Node: step.NodeUUID()})
		eventList = append(eventList, e)
	}

	err = action.Execute(context.Background(), run, step, eventLog)
	if err != nil {
		return nil, err
	}

	eventJSON := make([]json.RawMessage, len(eventList))
	for i, event := range eventList {
		// aside from unsupported actions, action examples aren't supposed to generate error events -
		// if they have, something went wrong
		if event.Type() == events.TypeError {
			errEvent := event.(*events.Error)
			if errEvent.Code != events.ErrorCodeActionUnsupported {
				return nil, fmt.Errorf("error event generated: %s", errEvent.Text)
			}
		}

		eventJSON[i], err = jsonx.MarshalPretty(event)
		if err != nil {
			return nil, err
		}
	}
	if len(eventList) == 1 {
		return eventJSON[0], err
	}
	js, err := jsonx.MarshalPretty(eventJSON)
	if err != nil {
		return nil, err
	}
	return js, nil
}
