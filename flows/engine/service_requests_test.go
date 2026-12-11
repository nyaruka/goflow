package engine_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/nyaruka/gocommon/jsonx"
	"github.com/nyaruka/goflow/assets"
	"github.com/nyaruka/goflow/core"
	"github.com/nyaruka/goflow/core/events"
	"github.com/nyaruka/goflow/flows"
	"github.com/nyaruka/goflow/flows/engine"
	"github.com/nyaruka/goflow/flows/resumes"
	"github.com/nyaruka/goflow/test"
	"github.com/nyaruka/goflow/test/services"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const requestsFlowUUID = "79a67c64-b43d-45f2-a5fc-1c2eeed6d04e"

// a background flow whose first node has actions before and after an LLM call. Tests swap the actions around it.
const requestsAssets = `{
	"flows": [
		{
			"uuid": "79a67c64-b43d-45f2-a5fc-1c2eeed6d04e",
			"name": "Requests",
			"spec_version": "14.0.0",
			"language": "eng",
			"type": "messaging_background",
			"nodes": [
				{
					"uuid": "32bc60ad-5c86-465e-a6b8-049c44ecce49",
					"actions": [
						{"type": "send_msg", "uuid": "9d9290a7-3713-4c22-8821-4af0a64c0821", "text": "One moment.."},
						{
							"type": "call_llm",
							"uuid": "3cd8f2db-8429-462e-ab93-8041dd23abf1",
							"llm": {"uuid": "1c06c884-39dd-4ce4-ad9f-9a01cbe6c000", "name": "Claude"},
							"instructions": "Translate to French",
							"input": "Hello @contact.name",
							"output_local": "_llm_output"
						},
						{"type": "set_run_result", "uuid": "d2f852ec-7b4e-457f-ae7f-f8b243c49ff5", "name": "Answer", "value": "@locals._llm_output"}
					],
					"exits": [{"uuid": "2d481ce6-efcf-4898-a825-f76208e32f2a", "destination_uuid": "145eb3d3-b841-4e66-abac-297ae525c7ad"}]
				},
				{
					"uuid": "145eb3d3-b841-4e66-abac-297ae525c7ad",
					"actions": [
						{"type": "send_msg", "uuid": "692926ea-09d6-4942-bd38-d266ec8d3716", "text": "It's @results.answer.value"}
					],
					"exits": [{"uuid": "43accf99-4940-44f7-926b-a8b35d9403d6"}]
				}
			]
		},
		{
			"uuid": "a8d27b94-d3d0-4a96-8074-0f162f342195",
			"name": "Child",
			"spec_version": "14.0.0",
			"language": "eng",
			"type": "messaging_background",
			"nodes": [
				{
					"uuid": "e97cd6d5-3354-4dbd-85bc-6c1f87849eec",
					"actions": [{"type": "send_msg", "uuid": "eb09bcb8-6ec0-4ad5-9bcb-4f5e3a73ca51", "text": "In the child"}],
					"exits": [{"uuid": "2b4a8ad8-15e3-42a5-8e7c-f2a2a83e7e1a"}]
				}
			]
		}
	],
	"models": [
		{"uuid": "1c06c884-39dd-4ce4-ad9f-9a01cbe6c000", "name": "Claude", "type": "anthropic", "roles": ["generate"]}
	]
}`

// replaces the action at the given index of the first node of the requests flow
func withAction(assetsJSON []byte, idx string, action string) []byte {
	return test.JSONReplace(assetsJSON, []string{"flows", "[0]", "nodes", "[0]", "actions", idx}, []byte(action))
}

func newDeferringEngine(maxSteps int) flows.Engine {
	return newEngine(true, maxSteps)
}

func newEngine(deferCalls bool, maxSteps int) flows.Engine {
	b := engine.NewBuilder().
		WithModelServiceFactory(func(*core.Model) (flows.ModelService, error) { return services.NewModel(), nil }).
		WithMaxStepsPerSprint(maxSteps)
	if deferCalls {
		b = b.WithDeferRequest(func(flows.Run, *flows.ServiceRequest) bool { return true })
	}
	return b.Build()
}

func eventTypes(sprints ...flows.Sprint) []string {
	types := make([]string, 0, 10)
	for _, sp := range sprints {
		for _, e := range sp.Events() {
			types = append(types, e.Type())
		}
	}
	return types
}

// marshals the given session and reads it back, as a caller would to store it while a deferred request is done
func reloadSession(t *testing.T, session flows.Session, sa flows.SessionAssets) flows.Session {
	s, err := session.Engine().ReadSession(sa, jsonx.MustMarshal(session), session.Environment(), session.Contact(), nil, assets.PanicOnMissing)
	require.NoError(t, err)
	return s
}

// does the given deferred request as a caller would, by reading it back from JSON and returning its response as
// JSON along with the request
func doRequest(t *testing.T, eng flows.Engine, sa flows.SessionAssets, deferred *flows.DeferredRequest) (flows.ServiceRequestUUID, *flows.ServiceRequest, *flows.ServiceResponse) {
	queued := &flows.DeferredRequest{}
	require.NoError(t, json.Unmarshal(jsonx.MustMarshal(deferred), queued))

	response := &flows.ServiceResponse{}
	require.NoError(t, json.Unmarshal(jsonx.MustMarshal(flows.DoServiceRequest(t.Context(), eng.Services(), sa, queued.Request)), response))

	return queued.UUID, queued.Request, response
}

// does each deferred request and responds with its response, until the session doesn't make another or limit is
// reached
func respondUntilDone(t *testing.T, session flows.Session, sa flows.SessionAssets, sprint flows.Sprint, limit int) (flows.Session, []flows.Sprint) {
	sprints := []flows.Sprint{sprint}

	for i := 0; i < limit && sprint.DeferredRequest() != nil; i++ {
		session = reloadSession(t, session, sa)
		uuid, request, response := doRequest(t, session.Engine(), sa, sprint.DeferredRequest())

		var err error
		sprint, err = session.Respond(t.Context(), uuid, request, response)
		require.NoError(t, err)
		sprints = append(sprints, sprint)
	}
	return session, sprints
}

func newSession(eng flows.Engine, assetsJSON []byte) (flows.SessionAssets, flows.Session, flows.Sprint) {
	return test.NewSessionBuilder().WithEngine(eng).WithAssetsJSON(assetsJSON).WithFlow(requestsFlowUUID).MustBuild()
}

func TestDeferredRequests(t *testing.T) {
	ctx := t.Context()

	// an engine that does requests itself runs the flow in a single sprint
	_, inline, inlineSprint := newSession(newEngine(false, 100), []byte(requestsAssets))

	assert.Equal(t, flows.SessionStatusCompleted, inline.Status())
	assert.Nil(t, inlineSprint.DeferredRequest())
	assert.Equal(t, flows.ServiceRequestUUID(""), inline.PendingRequest())
	assert.Equal(t, []string{"run_started", "msg_created", "llm_called", "run_result_changed", "msg_created", "run_ended"}, eventTypes(inlineSprint))

	// an engine that defers them ends the sprint at the request, after the actions before it
	eng := newDeferringEngine(100)
	sa, session, sprint1 := newSession(eng, []byte(requestsAssets))

	assert.Equal(t, flows.SessionStatusActive, session.Status())
	assert.Equal(t, core.RunStatusActive, session.Runs()[0].Status())
	assert.Equal(t, []string{"run_started", "msg_created"}, eventTypes(sprint1))

	// the request identifies the service which does it
	deferred := sprint1.DeferredRequest()
	require.NotNil(t, deferred)
	assert.Equal(t, deferred.UUID, session.PendingRequest())
	test.AssertEqualJSON(t, []byte(`{
		"service": "llm",
		"ref": "1c06c884-39dd-4ce4-ad9f-9a01cbe6c000",
		"function": "generate",
		"params": {"instructions": "Translate to French", "input": "Hello Bob", "max_tokens": 2500}
	}`), jsonx.MustMarshal(deferred.Request))

	// which can't be resumed like a waiting session
	_, err := session.Resume(ctx, resumes.NewMsg(events.NewMsgReceived(core.NewMsgIn("", nil, "Hi", nil, "", nil), "", "")))
	assert.Equal(t, engine.ErrorResumeNonWaitingSession, err.(*engine.Error).Code())

	// the session can be stored while the request is done elsewhere
	session = reloadSession(t, session, sa)
	assert.Equal(t, deferred.UUID, session.PendingRequest())

	uuid, request, response := doRequest(t, eng, sa, deferred)

	// a response to a different request is rejected without changing the session
	_, err = session.Respond(ctx, "0197b335-6ded-79a4-95a6-3af85b57f108", request, response)
	assert.Equal(t, engine.ErrorRespondWrongRequest, err.(*engine.Error).Code())
	assert.Equal(t, deferred.UUID, session.PendingRequest())

	// the response continues the node from the action which made the request
	sprint2, err := session.Respond(ctx, uuid, request, response)
	require.NoError(t, err)

	assert.Equal(t, flows.SessionStatusCompleted, session.Status())
	assert.Equal(t, flows.ServiceRequestUUID(""), session.PendingRequest())
	assert.Nil(t, sprint2.DeferredRequest())

	// with the same events, results and sprint count as when the engine did the request itself
	assert.Equal(t, eventTypes(inlineSprint), eventTypes(sprint1, sprint2))
	assert.Equal(t, inline.Runs()[0].Results().Get("answer").Value, session.Runs()[0].Results().Get("answer").Value)
	assert.Equal(t, inline.Sprints(), session.Sprints())

	llmCalled := sprint2.Events()[0].(*events.LLMCalled)
	assert.Equal(t, "Translate to French", llmCalled.Instructions)
	assert.Equal(t, "Hello Bob", llmCalled.Input)

	// and then there's nothing left to respond to
	_, err = session.Respond(ctx, uuid, request, response)
	assert.Equal(t, engine.ErrorRespondNoRequest, err.(*engine.Error).Code())
}

func TestDeferredRequestFailures(t *testing.T) {
	ctx := t.Context()

	tcs := []struct {
		name     string
		response *flows.ServiceResponse
		error    string
	}{
		{
			// e.g. the caller timed out waiting for it
			name:     "request failed",
			response: &flows.ServiceResponse{Error: "timed out"},
			error:    "timed out",
		},
		{
			name:     "result unreadable",
			response: &flows.ServiceResponse{Result: []byte(`"nonsense"`)},
			error:    "error reading result: json: cannot unmarshal string into Go value of type services.LLMGenerateResult",
		},
	}

	for _, tc := range tcs {
		sa, session, sprint1 := newSession(newDeferringEngine(100), []byte(requestsAssets))
		session = reloadSession(t, session, sa)

		deferred := sprint1.DeferredRequest()
		sprint2, err := session.Respond(ctx, deferred.UUID, deferred.Request, tc.response)
		require.NoError(t, err, "%s: unexpected error", tc.name)

		assert.Equal(t, flows.SessionStatusCompleted, session.Status(), "%s: status mismatch", tc.name)
		assert.Equal(t, []string{"error", "run_result_changed", "msg_created", "run_ended"}, eventTypes(sprint2), "%s: events mismatch", tc.name)
		assert.Equal(t, tc.error, sprint2.Events()[0].(*events.Error).Text, "%s: error mismatch", tc.name)
		assert.Equal(t, "<ERROR>", session.Runs()[0].Results().Get("answer").Value, "%s: result mismatch", tc.name)
	}
}

func TestDeferredRequestFlowChanged(t *testing.T) {
	ctx := t.Context()

	tcs := []struct {
		name    string
		changed []byte
		failure string
	}{
		{
			name:    "action removed",
			changed: test.JSONReplace([]byte(requestsAssets), []string{"flows", "[0]", "nodes", "[0]", "actions", "[1]", "uuid"}, []byte(`"653a3fa3-ff59-4a89-93c3-a8b9486ec479"`)),
			failure: "Can't continue from action which no longer exists",
		},
		{
			name:    "action changed type",
			changed: withAction([]byte(requestsAssets), "[1]", `{"type": "send_msg", "uuid": "3cd8f2db-8429-462e-ab93-8041dd23abf1", "text": "Hi"}`),
			failure: "Can't continue from action which has changed type",
		},
	}

	for _, tc := range tcs {
		eng := newDeferringEngine(100)
		sa, session, sprint1 := newSession(eng, []byte(requestsAssets))
		uuid, request, response := doRequest(t, eng, sa, sprint1.DeferredRequest())

		changedSA, err := test.CreateSessionAssets(tc.changed, "")
		require.NoError(t, err)

		session = reloadSession(t, session, changedSA)

		sprint2, err := session.Respond(ctx, uuid, request, response)
		require.NoError(t, err, "%s: unexpected error", tc.name)

		assert.Equal(t, flows.SessionStatusFailed, session.Status(), "%s: status mismatch", tc.name)
		assert.Equal(t, []string{"failure", "run_ended"}, eventTypes(sprint2), "%s: events mismatch", tc.name)
		assert.Equal(t, tc.failure, sprint2.Events()[0].(*events.Failure).Text, "%s: failure mismatch", tc.name)
	}
}

func TestDeferredRequestInBatchStart(t *testing.T) {
	// a group broadcast after the LLM call, which a batch start isn't allowed to make
	assetsJSON := withAction([]byte(requestsAssets), "[2]", `{"type": "send_broadcast", "uuid": "d2f852ec-7b4e-457f-ae7f-f8b243c49ff5", "contact_query": "name = Bob", "text": "Hi all"}`)

	_, inline, inlineSprint := test.NewSessionBuilder().WithEngine(newEngine(false, 100)).WithAssetsJSON(assetsJSON).WithFlow(requestsFlowUUID).WithBatchTrigger().MustBuild()
	require.Equal(t, flows.SessionStatusCompleted, inline.Status())
	assert.Equal(t, []string{"Can't send broadcasts to groups during batch starts"}, batchErrors(inlineSprint))

	// the batch start is still blocked once the session has been stored and read back while the request was done
	sa, session, sprint := test.NewSessionBuilder().WithEngine(newDeferringEngine(100)).WithAssetsJSON(assetsJSON).WithFlow(requestsFlowUUID).WithBatchTrigger().MustBuild()
	session, sprints := respondUntilDone(t, session, sa, sprint, 10)

	assert.Equal(t, flows.SessionStatusCompleted, session.Status())
	assert.Equal(t, eventTypes(inlineSprint), eventTypes(sprints...))
	assert.Equal(t, batchErrors(inlineSprint), batchErrors(sprints...))
	assert.NotContains(t, eventTypes(sprints...), "broadcast_created")
}

// gets the text of error events about batch starts
func batchErrors(sprints ...flows.Sprint) []string {
	var texts []string
	for _, sp := range sprints {
		for _, e := range sp.Events() {
			if err, ok := e.(*events.Error); ok && strings.Contains(err.Text, "batch") {
				texts = append(texts, err.Text)
			}
		}
	}
	return texts
}

func TestDeferredRequestAfterEnterFlow(t *testing.T) {
	// the node enters a subflow before making the request, so the request is done inline
	assetsJSON := withAction([]byte(requestsAssets), "[0]", `{"type": "enter_flow", "uuid": "9d9290a7-3713-4c22-8821-4af0a64c0821", "flow": {"uuid": "a8d27b94-d3d0-4a96-8074-0f162f342195", "name": "Child"}}`)

	_, inline, inlineSprint := newSession(newEngine(false, 100), assetsJSON)
	require.Equal(t, flows.SessionStatusCompleted, inline.Status())

	_, session, sprint := newSession(newDeferringEngine(100), assetsJSON)

	assert.Nil(t, sprint.DeferredRequest())
	assert.Equal(t, flows.SessionStatusCompleted, session.Status())
	assert.Equal(t, eventTypes(inlineSprint), eventTypes(sprint))
	assert.Contains(t, eventTypes(sprint), "llm_called")
	assert.Len(t, session.Runs(), 2)
}

func TestDeferredRequestStepLimit(t *testing.T) {
	// the node with the LLM call loops back to itself, so the flow never reaches a wait
	assetsJSON := test.JSONReplace([]byte(requestsAssets), []string{"flows", "[0]", "nodes", "[0]", "exits", "[0]", "destination_uuid"}, []byte(`"32bc60ad-5c86-465e-a6b8-049c44ecce49"`))

	// inline the step limit stops the loop within a sprint
	_, inline, _ := newSession(newEngine(false, 5), assetsJSON)
	assert.Equal(t, flows.SessionStatusFailed, inline.Status())

	// deferred, steps are counted across the responses, so the loop makes the same number of requests
	sa, session, sprint := newSession(newDeferringEngine(5), assetsJSON)
	session, sprints := respondUntilDone(t, session, sa, sprint, 100)

	assert.Equal(t, flows.SessionStatusFailed, session.Status())
	assert.Len(t, sprints, 6)
	assert.Equal(t, 1, session.Sprints())
}
