package engine_test

import (
	"strings"
	"testing"

	"github.com/nyaruka/gocommon/httpx"
	"github.com/nyaruka/gocommon/jsonx"
	"github.com/nyaruka/goflow/assets"
	"github.com/nyaruka/goflow/core"
	"github.com/nyaruka/goflow/core/events"
	"github.com/nyaruka/goflow/flows"
	"github.com/nyaruka/goflow/flows/engine"
	"github.com/nyaruka/goflow/flows/requests"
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

func newEngine(maxSteps int) flows.Engine {
	return engine.NewBuilder().
		WithModelServiceFactory(func(*core.Model) (flows.ModelService, error) { return services.NewModel(), nil }).
		WithMaxStepsPerSprint(maxSteps).
		Build()
}

// starts a session and makes its requests with engine.MakeRequests, without storing it in between
func newDirectSession(t *testing.T, b *test.SessionBuilder) (flows.Session, flows.Sprint) {
	_, session, sprint := b.KeepSuspended().MustBuild()
	sprint, err := engine.MakeRequests(t.Context(), session, sprint)
	require.NoError(t, err)
	return session, sprint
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

// marshals the given session and reads it back, as a caller would to store it while its pending request is made
func reloadSession(t *testing.T, session flows.Session, sa flows.SessionAssets) flows.Session {
	s, err := session.Engine().ReadSession(sa, jsonx.MustMarshal(session), session.Environment(), session.Contact(), nil, assets.PanicOnMissing)
	require.NoError(t, err)
	return s
}

// makes the given pending request as a caller would, by reading it back from JSON, and returns its response read back
// from JSON
func doRequest(t *testing.T, eng flows.Engine, sa flows.SessionAssets, pending *flows.PendingRequest) *flows.ServiceResponse {
	request, err := requests.Read(jsonx.MustMarshal(pending.Request))
	require.NoError(t, err)

	response, err := requests.ReadResponse(request, jsonx.MustMarshal(eng.Services().Do(t.Context(), sa, request)))
	require.NoError(t, err)

	return response
}

// makes each pending request and responds with its response, until the session isn't suspended or limit is reached
func respondUntilDone(t *testing.T, session flows.Session, sa flows.SessionAssets, sprint flows.Sprint, limit int) (flows.Session, []flows.Sprint) {
	sprints := []flows.Sprint{sprint}

	for i := 0; i < limit && session.PendingRequest() != nil; i++ {
		session = reloadSession(t, session, sa)
		pending := session.PendingRequest()

		var err error
		sprint, err = session.Respond(t.Context(), pending.UUID, doRequest(t, session.Engine(), sa, pending))
		require.NoError(t, err)
		sprints = append(sprints, sprint)
	}
	return session, sprints
}

func newSession(eng flows.Engine, assetsJSON []byte) (flows.SessionAssets, flows.Session, flows.Sprint) {
	return test.NewSessionBuilder().WithEngine(eng).WithAssetsJSON(assetsJSON).WithFlow(requestsFlowUUID).KeepSuspended().MustBuild()
}

func TestSuspendAtRequest(t *testing.T) {
	ctx := t.Context()

	// making each request as soon as the session suspends gives the whole sprint
	inline, inlineSprint := newDirectSession(t, test.NewSessionBuilder().WithEngine(newEngine(100)).WithAssetsJSON([]byte(requestsAssets)).WithFlow(requestsFlowUUID))

	assert.Equal(t, flows.SessionStatusCompleted, inline.Status())
	assert.Nil(t, inline.PendingRequest())
	assert.Equal(t, []string{"run_started", "msg_created", "llm_called", "run_result_changed", "msg_created", "run_ended"}, eventTypes(inlineSprint))

	// but the sprint ends at the request, after the actions before it
	eng := newEngine(100)
	sa, session, sprint1 := newSession(eng, []byte(requestsAssets))

	assert.Equal(t, flows.SessionStatusActive, session.Status())
	assert.Equal(t, core.RunStatusActive, session.Runs()[0].Status())
	assert.Equal(t, []string{"run_started", "msg_created"}, eventTypes(sprint1))

	pending := session.PendingRequest()
	require.NotNil(t, pending)
	test.AssertEqualJSON(t, []byte(`{
		"type": "model_generate",
		"model": {"uuid": "1c06c884-39dd-4ce4-ad9f-9a01cbe6c000", "name": "Claude"},
		"instructions": "Translate to French",
		"input": "Hello Bob",
		"max_tokens": 2500
	}`), jsonx.MustMarshal(pending.Request))

	// which can't be resumed like a waiting session
	_, err := session.Resume(ctx, resumes.NewMsg(events.NewMsgReceived(core.NewMsgIn("", nil, "Hi", nil, "", nil), "", "")))
	assert.Equal(t, engine.ErrorResumeNonWaitingSession, err.(*engine.Error).Code())

	// the session can be stored while the request is made elsewhere
	session = reloadSession(t, session, sa)
	assert.Equal(t, pending.UUID, session.PendingRequest().UUID)

	response := doRequest(t, eng, sa, session.PendingRequest())

	// a response to a different request is rejected without changing the session
	_, err = session.Respond(ctx, "0197b335-6ded-79a4-95a6-3af85b57f108", response)
	assert.Equal(t, engine.ErrorRespondWrongRequest, err.(*engine.Error).Code())
	assert.Equal(t, pending.UUID, session.PendingRequest().UUID)

	// the response continues the sprint, from the action which made the request
	sprint2, err := session.Respond(ctx, pending.UUID, response)
	require.NoError(t, err)

	assert.Equal(t, sprint1.UUID(), sprint2.UUID())
	assert.True(t, sprint2.IsInitial())
	assert.Equal(t, flows.SessionStatusCompleted, session.Status())
	assert.Nil(t, session.PendingRequest())

	// with the same events, results and sprint count as when the request was made straight away
	assert.Equal(t, eventTypes(inlineSprint), eventTypes(sprint1, sprint2))
	assert.Equal(t, inline.Runs()[0].Results().Get("answer").Value, session.Runs()[0].Results().Get("answer").Value)
	assert.Equal(t, inline.Sprints(), session.Sprints())

	llmCalled := sprint2.Events()[0].(*events.LLMCalled)
	assert.Equal(t, "Translate to French", llmCalled.Instructions)
	assert.Equal(t, "Hello Bob", llmCalled.Input)

	// and then there's nothing left to respond to
	_, err = session.Respond(ctx, pending.UUID, response)
	assert.Equal(t, engine.ErrorRespondNoRequest, err.(*engine.Error).Code())
}

func TestSuspendAtRequestErrors(t *testing.T) {
	sa, session, _ := newSession(newEngine(100), []byte(requestsAssets))
	session = reloadSession(t, session, sa)

	// e.g. the caller timed out waiting for it
	sprint2, err := session.Respond(t.Context(), session.PendingRequest().UUID, &flows.ServiceResponse{Error: flows.NewServiceError("timed out", "")})
	require.NoError(t, err)

	assert.Equal(t, flows.SessionStatusCompleted, session.Status())
	assert.Equal(t, []string{"error", "run_result_changed", "msg_created", "run_ended"}, eventTypes(sprint2))
	assert.Equal(t, "timed out", sprint2.Events()[0].(*events.Error).Text)
	assert.Equal(t, "<ERROR>", session.Runs()[0].Results().Get("answer").Value)
}

func TestSuspendAtRequestFlowChanged(t *testing.T) {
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
		eng := newEngine(100)
		sa, session, _ := newSession(eng, []byte(requestsAssets))
		pending := session.PendingRequest()
		response := doRequest(t, eng, sa, pending)

		changedSA, err := test.CreateSessionAssets(tc.changed, "")
		require.NoError(t, err)

		session = reloadSession(t, session, changedSA)

		sprint2, err := session.Respond(ctx, pending.UUID, response)
		require.NoError(t, err, "%s: unexpected error", tc.name)

		assert.Equal(t, flows.SessionStatusFailed, session.Status(), "%s: status mismatch", tc.name)
		assert.Equal(t, []string{"failure", "run_ended"}, eventTypes(sprint2), "%s: events mismatch", tc.name)
		assert.Equal(t, tc.failure, sprint2.Events()[0].(*events.Failure).Text, "%s: failure mismatch", tc.name)
	}
}

func TestSuspendAtRequestInBatchStart(t *testing.T) {
	// a group broadcast after the LLM call, which a batch start isn't allowed to make
	assetsJSON := withAction([]byte(requestsAssets), "[2]", `{"type": "send_broadcast", "uuid": "d2f852ec-7b4e-457f-ae7f-f8b243c49ff5", "contact_query": "name = Bob", "text": "Hi all"}`)

	inline, inlineSprint := newDirectSession(t, test.NewSessionBuilder().WithEngine(newEngine(100)).WithAssetsJSON(assetsJSON).WithFlow(requestsFlowUUID).WithBatchTrigger())
	require.Equal(t, flows.SessionStatusCompleted, inline.Status())
	assert.Equal(t, []string{"Can't send broadcasts to groups during batch starts"}, batchErrors(inlineSprint))

	// the batch start is still blocked once the session has been stored and read back while the request was made
	sa, session, sprint := test.NewSessionBuilder().WithEngine(newEngine(100)).WithAssetsJSON(assetsJSON).WithFlow(requestsFlowUUID).WithBatchTrigger().KeepSuspended().MustBuild()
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

func TestSuspendAtRequestInResume(t *testing.T) {
	// a node which waits for a message, then a node which makes the request with the message in its input
	assetsJSON := test.JSONReplace([]byte(requestsAssets), []string{"flows", "[0]", "nodes", "[0]"}, []byte(`{
		"uuid": "32bc60ad-5c86-465e-a6b8-049c44ecce49",
		"actions": [],
		"router": {
			"type": "switch",
			"wait": {"type": "msg"},
			"categories": [{"uuid": "4f8b4bb5-9ad5-4b6a-a1b1-1f8d8a2b6f0e", "name": "All", "exit_uuid": "2d481ce6-efcf-4898-a825-f76208e32f2a"}],
			"default_category_uuid": "4f8b4bb5-9ad5-4b6a-a1b1-1f8d8a2b6f0e",
			"operand": "@input.text",
			"cases": []
		},
		"exits": [{"uuid": "2d481ce6-efcf-4898-a825-f76208e32f2a", "destination_uuid": "b1b7e8a4-7a7c-4b8c-9a4e-0d1d1c1f9a11"}]
	}`))
	assetsJSON = test.JSONReplace(assetsJSON, []string{"flows", "[0]", "nodes", "[2]"}, []byte(`{
		"uuid": "b1b7e8a4-7a7c-4b8c-9a4e-0d1d1c1f9a11",
		"actions": [
			{
				"type": "call_llm",
				"uuid": "3cd8f2db-8429-462e-ab93-8041dd23abf1",
				"llm": {"uuid": "1c06c884-39dd-4ce4-ad9f-9a01cbe6c000", "name": "Claude"},
				"instructions": "Translate to French",
				"input": "@input.text",
				"output_local": "_llm_output"
			},
			{"type": "set_run_result", "uuid": "d2f852ec-7b4e-457f-ae7f-f8b243c49ff5", "name": "Answer", "value": "@locals._llm_output @resume.type"}
		],
		"exits": [{"uuid": "6e2b2d5e-6d0d-4c8c-9a2e-3d7b6b0f6c55", "destination_uuid": "145eb3d3-b841-4e66-abac-297ae525c7ad"}]
	}`))
	assetsJSON = test.JSONReplace(assetsJSON, []string{"flows", "[0]", "type"}, []byte(`"messaging"`))

	eng := newEngine(100)
	sa, session, sprint1 := newSession(eng, assetsJSON)
	require.Equal(t, flows.SessionStatusWaiting, session.Status())

	resume := resumes.NewMsg(events.NewMsgReceived(core.NewMsgIn("", nil, "Hi there", nil, "", nil), "", ""))
	sprint2, err := session.Resume(t.Context(), resume)
	require.NoError(t, err)
	assert.NotEqual(t, sprint1.UUID(), sprint2.UUID())
	assert.False(t, sprint2.IsInitial())

	// the resume is still in the context once the session has been stored and read back
	session = reloadSession(t, session, sa)
	pending := session.PendingRequest()
	require.NotNil(t, pending)

	sprint3, err := session.Respond(t.Context(), pending.UUID, doRequest(t, eng, sa, pending))
	require.NoError(t, err)

	assert.Equal(t, sprint2.UUID(), sprint3.UUID())
	assert.False(t, sprint3.IsInitial())
	assert.Equal(t, flows.SessionStatusCompleted, session.Status())
	assert.Equal(t, "Hi there", sprint3.Events()[0].(*events.LLMCalled).Input)
	assert.Equal(t, 2, session.Sprints())
	assert.Regexp(t, ` msg$`, session.Runs()[0].Results().Get("answer").Value)
}

func TestSuspendAtRequestAfterEnterFlow(t *testing.T) {
	// the node enters a subflow before making the request, so the subflow is kept with the request until it starts
	assetsJSON := withAction([]byte(requestsAssets), "[0]", `{"type": "enter_flow", "uuid": "9d9290a7-3713-4c22-8821-4af0a64c0821", "flow": {"uuid": "a8d27b94-d3d0-4a96-8074-0f162f342195", "name": "Child"}}`)

	inline, inlineSprint := newDirectSession(t, test.NewSessionBuilder().WithEngine(newEngine(100)).WithAssetsJSON(assetsJSON).WithFlow(requestsFlowUUID))
	require.Equal(t, flows.SessionStatusCompleted, inline.Status())

	sa, session, sprint := newSession(newEngine(100), assetsJSON)
	require.NotNil(t, session.PendingRequest())
	assert.Len(t, session.Runs(), 1)

	session, sprints := respondUntilDone(t, session, sa, sprint, 10)

	assert.Equal(t, flows.SessionStatusCompleted, session.Status())
	assert.Equal(t, eventTypes(inlineSprint), eventTypes(sprints...))
	assert.Equal(t, []string{"llm_called", "run_result_changed", "run_started", "msg_created", "run_ended"}, eventTypes(sprints[1])[:5])
	assert.Len(t, session.Runs(), 2)
}

func TestSuspendAtRequestAfterEnterFlowRemoved(t *testing.T) {
	assetsJSON := withAction([]byte(requestsAssets), "[0]", `{"type": "enter_flow", "uuid": "9d9290a7-3713-4c22-8821-4af0a64c0821", "flow": {"uuid": "a8d27b94-d3d0-4a96-8074-0f162f342195", "name": "Child"}}`)

	eng := newEngine(100)
	sa, session, _ := newSession(eng, assetsJSON)
	pending := session.PendingRequest()
	response := doRequest(t, eng, sa, pending)

	// the subflow is deleted while the request is made
	changedSA, err := test.CreateSessionAssets(test.JSONReplace(assetsJSON, []string{"flows", "[1]", "uuid"}, []byte(`"f1c5a2ab-3b8f-4a11-9d6b-6b1f7a2e0c33"`)), "")
	require.NoError(t, err)

	session = reloadSession(t, session, changedSA)
	sprint, err := session.Respond(t.Context(), pending.UUID, response)
	require.NoError(t, err)

	assert.Equal(t, flows.SessionStatusFailed, session.Status())
	assert.Equal(t, "Can't continue with missing flow asset a8d27b94-d3d0-4a96-8074-0f162f342195", sprint.Events()[0].(*events.Failure).Text)
}

func TestSuspendAtRequestStepLimit(t *testing.T) {
	// the node with the LLM call loops back to itself, so the flow never reaches a wait
	assetsJSON := test.JSONReplace([]byte(requestsAssets), []string{"flows", "[0]", "nodes", "[0]", "exits", "[0]", "destination_uuid"}, []byte(`"32bc60ad-5c86-465e-a6b8-049c44ecce49"`))

	// steps are counted across the responses, so the step limit stops the loop within a sprint
	sa, session, sprint := newSession(newEngine(5), assetsJSON)
	session, sprints := respondUntilDone(t, session, sa, sprint, 100)

	assert.Equal(t, flows.SessionStatusFailed, session.Status())
	assert.Len(t, sprints, 6)
	assert.Equal(t, 1, session.Sprints())
}

// a flow which makes each type of service request, and then an LLM call in a subflow
const allRequestsAssets = `{
	"flows": [
		{
			"uuid": "5c3a2b2a-6b4e-4b1e-9c4e-1f2d8a1c7b01",
			"name": "All Requests",
			"spec_version": "14.7.0",
			"language": "eng",
			"type": "messaging_background",
			"nodes": [
				{
					"uuid": "0b1c2d3e-4f50-4a61-8b72-93a4b5c6d701",
					"actions": [
						{"type": "call_webhook", "uuid": "1a2b3c4d-0001-4000-8000-000000000001", "method": "GET", "url": "http://temba.io/", "result_name": "Webhook"},
						{"type": "call_resthook", "uuid": "1a2b3c4d-0002-4000-8000-000000000002", "resthook": "new-registration", "result_name": "Resthook"},
						{
							"type": "call_classifier",
							"uuid": "1a2b3c4d-0003-4000-8000-000000000003",
							"model": {"uuid": "51ade705-8338-40a9-8a77-37657a936966", "name": "Claude"},
							"input": "I want to book a flight",
							"options": [{"name": "Flights"}, {"name": "Hotels"}],
							"required_confidence": "none",
							"output_local": "_classification"
						},
						{"type": "set_run_result", "uuid": "1a2b3c4d-0004-4000-8000-000000000004", "name": "Intent", "value": "@locals._classification"},
						{"type": "send_email", "uuid": "1a2b3c4d-0005-4000-8000-000000000005", "addresses": ["bob@example.com"], "subject": "Hi", "body": "Hello"},
						{"type": "transfer_airtime", "uuid": "1a2b3c4d-0006-4000-8000-000000000006", "amounts": {"RWF": 500}},
						{"type": "set_run_result", "uuid": "1a2b3c4d-0007-4000-8000-000000000007", "name": "Transfer", "value": "@locals._new_transfer"}
					],
					"exits": [{"uuid": "0b1c2d3e-4f50-4a61-8b72-93a4b5c6d7e1", "destination_uuid": "0b1c2d3e-4f50-4a61-8b72-93a4b5c6d702"}]
				},
				{
					"uuid": "0b1c2d3e-4f50-4a61-8b72-93a4b5c6d702",
					"actions": [{"type": "enter_flow", "uuid": "1a2b3c4d-0008-4000-8000-000000000008", "flow": {"uuid": "5c3a2b2a-6b4e-4b1e-9c4e-1f2d8a1c7b02", "name": "Child"}}],
					"router": {
						"type": "switch",
						"categories": [{"uuid": "2b3c4d5e-0001-4000-8000-000000000001", "name": "Complete", "exit_uuid": "0b1c2d3e-4f50-4a61-8b72-93a4b5c6d7e2"}],
						"default_category_uuid": "2b3c4d5e-0001-4000-8000-000000000001",
						"operand": "@child.status",
						"cases": []
					},
					"exits": [{"uuid": "0b1c2d3e-4f50-4a61-8b72-93a4b5c6d7e2", "destination_uuid": "0b1c2d3e-4f50-4a61-8b72-93a4b5c6d703"}]
				},
				{
					"uuid": "0b1c2d3e-4f50-4a61-8b72-93a4b5c6d703",
					"actions": [{"type": "set_run_result", "uuid": "1a2b3c4d-0009-4000-8000-000000000009", "name": "Answer", "value": "@child.results.answer.value"}],
					"exits": [{"uuid": "0b1c2d3e-4f50-4a61-8b72-93a4b5c6d7e3"}]
				}
			]
		},
		{
			"uuid": "5c3a2b2a-6b4e-4b1e-9c4e-1f2d8a1c7b02",
			"name": "Child",
			"spec_version": "14.7.0",
			"language": "eng",
			"type": "messaging_background",
			"nodes": [
				{
					"uuid": "0b1c2d3e-4f50-4a61-8b72-93a4b5c6d711",
					"actions": [
						{
							"type": "call_llm",
							"uuid": "1a2b3c4d-0010-4000-8000-000000000010",
							"llm": {"uuid": "51ade705-8338-40a9-8a77-37657a936966", "name": "Claude"},
							"instructions": "Translate to French",
							"input": "Hello",
							"output_local": "_llm_output"
						},
						{"type": "set_run_result", "uuid": "1a2b3c4d-0011-4000-8000-000000000011", "name": "Answer", "value": "@locals._llm_output"}
					],
					"exits": [{"uuid": "0b1c2d3e-4f50-4a61-8b72-93a4b5c6d7f1"}]
				}
			]
		}
	],
	"models": [
		{"uuid": "51ade705-8338-40a9-8a77-37657a936966", "name": "Claude", "type": "anthropic", "roles": ["generate", "classify"]}
	],
	"resthooks": [
		{"slug": "new-registration", "subscribers": ["http://temba.io/hook"]}
	]
}`

func TestSuspendAtEachRequestType(t *testing.T) {
	newMocks := func() map[string][]*httpx.MockResponse {
		return map[string][]*httpx.MockResponse{
			"http://temba.io/":     {httpx.NewMockResponse(200, nil, []byte(`{"ok": true}`))},
			"http://temba.io/hook": {httpx.NewMockResponse(200, nil, []byte(`{"id": 123}`))},
		}
	}

	build := func(eng flows.Engine) (flows.SessionAssets, flows.Session, flows.Sprint) {
		return test.NewSessionBuilder().WithEngine(eng).WithAssetsJSON([]byte(allRequestsAssets)).WithFlow("5c3a2b2a-6b4e-4b1e-9c4e-1f2d8a1c7b01").KeepSuspended().MustBuild()
	}

	_, inline, inlineSprint := build(test.NewMockedEngine(newMocks()))
	inlineSprint, err := engine.MakeRequests(t.Context(), inline, inlineSprint)
	require.NoError(t, err)
	require.Equal(t, flows.SessionStatusCompleted, inline.Status())

	// stored and read back each time before responding
	sa, session, sprint := build(test.NewMockedEngine(newMocks()))
	sprints := []flows.Sprint{sprint}
	var requestTypes []string
	var transferUUID events.EventUUID

	for session.PendingRequest() != nil {
		session = reloadSession(t, session, sa)
		pending := session.PendingRequest()
		requestTypes = append(requestTypes, pending.Request.Type())
		if airtime, ok := pending.Request.(*requests.AirtimeCreate); ok {
			transferUUID = airtime.TransferUUID
		}

		sprint, err := session.Respond(t.Context(), pending.UUID, doRequest(t, session.Engine(), sa, pending))
		require.NoError(t, err)
		sprints = append(sprints, sprint)
	}

	assert.Equal(t, flows.SessionStatusCompleted, session.Status())
	assert.Equal(t, []string{"webhook_call", "resthook_call", "model_classify", "email_send", "airtime_create", "model_generate"}, requestTypes)
	assert.Equal(t, eventTypes(inlineSprint), eventTypes(sprints...))
	assert.NotEmpty(t, transferUUID)

	for i, r := range session.Runs() {
		for _, name := range []string{"webhook", "resthook", "intent", "transfer", "answer"} {
			expected, actual := inline.Runs()[i].Results().Get(name), r.Results().Get(name)
			if i == 0 {
				require.NotNil(t, expected, "result %s of parent run", name)
			}
			if expected == nil {
				assert.Nil(t, actual, "result %s of run %d", name, i)
			} else if assert.NotNil(t, actual, "result %s of run %d", name, i) {
				if name == "transfer" {
					assert.Equal(t, string(transferUUID), actual.Value, "result %s of run %d", name, i)
				} else {
					assert.Equal(t, expected.Value, actual.Value, "result %s of run %d", name, i)
					assert.Equal(t, expected.Category, actual.Category, "result %s of run %d", name, i)
				}
			}
		}
	}
	assert.NotEmpty(t, session.Runs()[0].Results().Get("answer").Value)
}
