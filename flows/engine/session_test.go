package engine_test

import (
	"encoding/json"
	"os"
	"sort"
	"testing"
	"time"

	"github.com/nyaruka/gocommon/dates"
	"github.com/nyaruka/gocommon/i18n"
	"github.com/nyaruka/gocommon/jsonx"
	"github.com/nyaruka/goflow/assets"
	"github.com/nyaruka/goflow/assets/static"
	"github.com/nyaruka/goflow/core"
	"github.com/nyaruka/goflow/core/events"
	"github.com/nyaruka/goflow/envs"
	"github.com/nyaruka/goflow/excellent/types"
	"github.com/nyaruka/goflow/flows"
	"github.com/nyaruka/goflow/flows/engine"
	"github.com/nyaruka/goflow/flows/resumes"
	"github.com/nyaruka/goflow/flows/triggers"
	"github.com/nyaruka/goflow/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEvaluateTemplate(t *testing.T) {
	testFile, err := os.ReadFile("testdata/templates.json")
	require.NoError(t, err)

	test.MockUniverse()

	server := test.NewHTTPServer(49992, test.MockWebhooksHandler)
	defer server.Close()

	sessionWithURNs, _, err := test.CreateTestSession(server.URL, envs.RedactionPolicyNone)
	require.NoError(t, err)
	sessionWithoutURNs, _, err := test.CreateTestSession(server.URL, envs.RedactionPolicyURNs)
	require.NoError(t, err)

	tests := []struct {
		Template   string `json:"template"`
		RedactURNs bool   `json:"redact_urns,omitempty"`

		Output     string          `json:"output,omitempty"`
		OutputJSON json.RawMessage `json:"output_json,omitempty"`
		Events     json.RawMessage `json:"events,omitempty"`
	}{}

	jsonx.MustUnmarshal(testFile, &tests)

	for i, tc := range tests {
		var run flows.Run
		if tc.RedactURNs {
			run = sessionWithoutURNs.Runs()[0]
		} else {
			run = sessionWithURNs.Runs()[0]
		}

		log := test.NewEventLog()
		eval, _ := run.EvaluateTemplate(t.Context(), tc.Template, log.Log)

		// clone test case and populate with actual values
		actual := tc
		if tc.OutputJSON != nil {
			actual.OutputJSON = []byte(eval)
		} else {
			actual.Output = eval
		}

		actual.Events = jsonx.MustMarshal(log.Events)

		if !test.UpdateSnapshots {
			if tc.OutputJSON != nil {
				test.AssertEqualJSON(t, tc.OutputJSON, actual.OutputJSON, "output mismatch evaluating template: '%s'", tc.Template)
			} else {
				assert.Equal(t, tc.Output, actual.Output, "output mismatch evaluating template: '%s'", tc.Template)
			}
			test.AssertEqualJSON(t, tc.Events, actual.Events, "events mismatch evaluating template: '%s'", tc.Template)
		} else {
			tests[i] = actual
		}
	}

	if test.UpdateSnapshots {
		actualJSON, err := jsonx.MarshalPretty(tests)
		require.NoError(t, err)

		err = os.WriteFile("testdata/templates.json", actualJSON, 0666)
		require.NoError(t, err)
	}
}

func BenchmarkEvaluateTemplate(b *testing.B) {
	testFile, err := os.ReadFile("testdata/templates.json")
	require.NoError(b, err)

	session, _, err := test.CreateTestSession("http://localhost", envs.RedactionPolicyNone)
	require.NoError(b, err)

	run := session.Runs()[0]

	tests := []struct {
		Template   string `json:"template"`
		RedactURNs bool   `json:"redact_urns,omitempty"`

		Output string `json:"output,omitempty"`
		Error  string `json:"error,omitempty"`
	}{}

	jsonx.MustUnmarshal(testFile, &tests)

	logEvent := func(e events.Event) {}

	for n := 0; n < b.N; n++ {
		for _, tc := range tests {
			run.EvaluateTemplate(b.Context(), tc.Template, logEvent)
		}
	}
}

func BenchmarkEvaluateTemplateValueLiteral(b *testing.B) {
	session, _, err := test.CreateTestSession("http://localhost", envs.RedactionPolicyNone)
	require.NoError(b, err)

	run := session.Runs()[0]
	logEvent := func(e events.Event) {}

	b.ReportAllocs()
	for b.Loop() {
		run.EvaluateTemplateValue(b.Context(), "yes", logEvent)
	}
}

func TestReadWithMissingAssets(t *testing.T) {
	// create standard test session and marshal to JSON
	session, _, err := test.CreateTestSession("", envs.RedactionPolicyNone)
	require.NoError(t, err)

	sessionJSON, err := jsonx.Marshal(session)
	require.NoError(t, err)

	// try to read it back but with no assets
	sessionAssets, err := engine.NewSessionAssets(session.Environment(), static.NewEmptySource(), nil)
	require.NoError(t, err)

	missingAssets := make([]assets.Reference, 0)
	missing := func(a assets.Reference, err error) { missingAssets = append(missingAssets, a) }

	eng := engine.NewBuilder().Build()
	_, err = eng.ReadSession(sessionAssets, sessionJSON, session.Environment(), session.Contact(), nil, missing)
	require.NoError(t, err)

	refs := make([]string, len(missingAssets))
	for i := range missingAssets {
		refs[i] = missingAssets[i].String()
	}

	// ordering isn't deterministic so sort A-Z
	sort.Strings(refs)

	assert.Equal(t, []string{
		"channel[uuid=57f1078f-88aa-46f4-a59a-948a5739c03d,name=Android Channel]",
		"flow[uuid=50c3706e-fedb-42c0-8eab-dda3335714b7,name=Registration]",
		"flow[uuid=b7cf0d83-f1c9-411c-96fd-c511a4cfa86d,name=Collect Age]",
	}, refs)
}

func TestQueryBasedGroupReevaluationOnTrigger(t *testing.T) {
	assetsJSON, err := os.ReadFile("testdata/smart_groups.json")
	require.NoError(t, err)

	sa, err := test.CreateSessionAssets(assetsJSON, "")
	require.NoError(t, err)

	// contact is in wrong groups
	contact, err := core.ReadContact(sa, []byte(`{
		"uuid": "6d116680-eab9-460a-9c6e-1f05d3c5b5d6",
		"status": "active",
		"created_on": "2018-06-20T11:40:30.123456789-00:00",
        "groups": [
            {"uuid": "047de1c9-9189-4f4c-aa04-bff0a4c2efb6", "name": "Males"}
        ],
        "fields": {
            "gender": {
                "text": "Female"
			}
		}
	}`), assets.PanicOnMissing)
	require.NoError(t, err)

	env := envs.NewBuilder().Build()
	trigger := triggers.NewBuilder(assets.NewFlowReference("1b462ce8-983a-4393-b133-e15a0efdb70c", "")).Manual().Build()
	eng := engine.NewBuilder().Build()

	session, sprint, err := eng.NewSession(t.Context(), sa, env, contact, trigger, nil)
	require.NoError(t, err)

	assert.Equal(t, 3, len(sprint.Events()))
	assert.Equal(t, "contact_groups_changed", sprint.Events()[0].Type())
	assert.Equal(t, "run_started", sprint.Events()[1].Type())
	assert.Equal(t, "run_ended", sprint.Events()[2].Type())
	assert.Equal(t, 1, session.Contact().Groups().Count())
	assert.Equal(t, "Females", session.Contact().Groups().All()[0].Name())
}

func TestRunResuming(t *testing.T) {
	assetsJSON, err := os.ReadFile("testdata/subflows.json")
	require.NoError(t, err)

	_, session, sprint := test.NewSessionBuilder().WithAssetsJSON(assetsJSON).WithFlow("72162f46-dce3-4798-9f19-384a2447efc5").MustBuild()

	// each run should be marked as completed
	assert.Equal(t, 3, len(session.Runs()))
	assert.Equal(t, core.RunStatusCompleted, session.Runs()[0].Status())
	assert.Equal(t, core.RunStatusCompleted, session.Runs()[1].Status())
	assert.Equal(t, core.RunStatusCompleted, session.Runs()[2].Status())
	assert.Len(t, sprint.Flows(), 3)

	// change the UUID of the third flow so the enter_flow in the second flow will error
	assetsWithoutChildFlow := test.JSONReplace(assetsJSON, []string{"flows", "[2]", "uuid"}, []byte(`"653a3fa3-ff59-4a89-93c3-a8b9486ec479"`))

	_, session, _ = test.NewSessionBuilder().WithAssetsJSON(assetsWithoutChildFlow).WithFlow("72162f46-dce3-4798-9f19-384a2447efc5").MustBuild()

	// each run should be marked as failed
	assert.Equal(t, 2, len(session.Runs()))
	assert.Equal(t, core.RunStatusFailed, session.Runs()[0].Status())
	assert.Equal(t, core.RunStatusFailed, session.Runs()[1].Status())
}

func TestResumeAfterWaitWithMissingFlowAssets(t *testing.T) {
	assetsJSON, err := os.ReadFile("../../test/testdata/runner/subflow.json")
	require.NoError(t, err)

	_, session1, _ := test.NewSessionBuilder().WithAssetsJSON(assetsJSON).WithFlow("76f0a02f-3b75-4b86-9064-e9195e1b3a02").MustBuild()

	assert.Equal(t, flows.SessionStatusWaiting, session1.Status())
	assert.Equal(t, core.RunStatusActive, session1.Runs()[0].Status())
	assert.Equal(t, core.RunStatusWaiting, session1.Runs()[1].Status())

	// change the UUID of the child flow so it will effectively be missing
	assetsWithoutChildFlow := test.JSONReplace(assetsJSON, []string{"flows", "[1]", "uuid"}, []byte(`"653a3fa3-ff59-4a89-93c3-a8b9486ec479"`))

	sa, err := test.CreateSessionAssets(assetsWithoutChildFlow, "")
	require.NoError(t, err)

	session2, _, err := test.ResumeSession(session1, sa, "Hello")
	require.NoError(t, err)

	// should have a failed session (with no runs left was active/waiting)
	assert.Equal(t, flows.SessionStatusFailed, session2.Status())
	assert.Equal(t, core.RunStatusFailed, session2.Runs()[0].Status())
	assert.Equal(t, core.RunStatusFailed, session2.Runs()[1].Status())

	// change the UUID of the parent flow so it will effectively be missing
	assetsWithoutParentFlow := test.JSONReplace(assetsJSON, []string{"flows", "[0]", "uuid"}, []byte(`"653a3fa3-ff59-4a89-93c3-a8b9486ec479"`))

	sa, err = test.CreateSessionAssets(assetsWithoutParentFlow, "")
	require.NoError(t, err)

	session3, _, err := test.ResumeSession(session1, sa, "Hello")
	require.NoError(t, err)

	// should have an failed session
	assert.Equal(t, flows.SessionStatusFailed, session3.Status())
	assert.Equal(t, core.RunStatusFailed, session3.Runs()[0].Status())
	assert.Equal(t, core.RunStatusCompleted, session3.Runs()[1].Status())
}

func TestWaitTimeout(t *testing.T) {
	defer dates.SetNowFunc(time.Now)

	t1 := time.Date(2018, 4, 11, 13, 24, 30, 123456000, time.UTC)
	dates.SetNowFunc(dates.NewFixedNow(t1))

	_, session, sprint := test.NewSessionBuilder().WithAssetsPath("testdata/timeout_test.json").WithFlow("76f0a02f-3b75-4b86-9064-e9195e1b3a02").MustBuild()

	require.Equal(t, 1, len(session.Runs()[0].Path()))
	run := session.Runs()[0]

	require.Equal(t, 3, len(sprint.Events()))
	require.Equal(t, "run_started", sprint.Events()[0].Type())
	require.Equal(t, "msg_created", sprint.Events()[1].Type())
	require.Equal(t, "msg_wait", sprint.Events()[2].Type())

	// check our wait has a timeout
	waitEvent := sprint.Events()[2].(*events.MsgWait)
	require.Equal(t, 600, *waitEvent.TimeoutSeconds)

	sprint, err := session.Resume(t.Context(), resumes.NewWaitTimeout(events.NewWaitTimedOut()))
	require.NoError(t, err)

	require.Equal(t, flows.SessionStatusCompleted, session.Status())
	require.Equal(t, 2, len(run.Path()))
	require.Equal(t, 3, len(sprint.Events()))

	result := run.Results().Get("favorite_color")
	require.Equal(t, "Timeout", result.Category)
	require.Equal(t, "", result.Value)
	require.Equal(t, "", result.Input)
}

func TestCurrentContext(t *testing.T) {
	ctx := t.Context()

	_, session, _ := test.NewSessionBuilder().WithAssetsPath("../../test/testdata/runner/subflow_loop_with_wait.json").WithFlow("76f0a02f-3b75-4b86-9064-e9195e1b3a02").MustBuild()

	assert.Equal(t, string(flows.SessionStatusWaiting), string(session.Status()))

	context := session.CurrentContext()
	assert.NotNil(t, context)

	runContext, _ := context.Get("run")
	flowContext, _ := runContext.(*types.XObject).Get("flow")
	flowName, _ := flowContext.(*types.XObject).Get("name")
	assert.Equal(t, types.NewXText("Child flow"), flowName)

	// check we can marshal it
	_, err := jsonx.Marshal(context)
	assert.NoError(t, err)

	// end it
	session.Resume(ctx, resumes.NewWaitExpiration(events.NewWaitExpired()))
	assert.Equal(t, flows.SessionStatusCompleted, session.Status())

	// can still get context of completed session
	context = session.CurrentContext()
	assert.NotNil(t, context)

	runContext, _ = context.Get("run")
	flowContext, _ = runContext.(*types.XObject).Get("flow")
	flowName, _ = flowContext.(*types.XObject).Get("name")
	assert.Equal(t, types.NewXText("Parent Flow"), flowName)
}

func TestSessionHistory(t *testing.T) {
	env := envs.NewBuilder().Build()

	source, err := static.NewSource([]byte(`{
		"flows": [
			{
				"uuid": "5472a1c3-63e1-484f-8485-cc8ecb16a058",
				"name": "Empty",
				"spec_version": "13.1.0",
				"language": "eng",
				"type": "messaging",
				"nodes": []
			}
		]
	}`))
	require.NoError(t, err)

	sa, err := engine.NewSessionAssets(env, source, nil)
	require.NoError(t, err)

	flow := assets.NewFlowReference("5472a1c3-63e1-484f-8485-cc8ecb16a058", "Inception")
	contact := core.NewEmptyContact(sa, "Bob", i18n.Language("eng"), nil)

	// trigger session manually which will have no history
	eng := engine.NewBuilder().Build()
	session1, _, err := eng.NewSession(t.Context(), sa, env, contact, triggers.NewBuilder(flow).Manual().Build(), nil)
	require.NoError(t, err)

	assert.Equal(t, core.EmptyHistory, session1.History())

	// trigger another session from that session
	runSummary := session1.Runs()[0].Snapshot()
	runSummaryJSON := jsonx.MustMarshal(runSummary)
	history := flows.NewChildHistory(session1)

	session2, _, err := eng.NewSession(t.Context(), sa, env, contact, triggers.NewBuilder(flow).FlowAction(history, runSummaryJSON).Build(), nil)
	require.NoError(t, err)

	assert.Equal(t, &core.SessionHistory{
		ParentUUID:          session1.UUID(),
		Ancestors:           1,
		AncestorsSinceInput: 1,
	}, session2.History())
}

func TestMaxSprintsPerSession(t *testing.T) {
	ctx := t.Context()
	_, session, _ := test.NewSessionBuilder().WithAssetsPath("../../test/testdata/runner/two_questions.json").WithFlow("615b8a0f-588c-4d20-a05f-363b0b4ce6f4").MustBuild()
	require.Equal(t, flows.SessionStatusWaiting, session.Status())

	numResumes := 0
	for {
		msg := core.NewMsgIn("tel:+593979123456", nil, "Teal", nil, "SMS1234", nil)
		resume := resumes.NewMsg(events.NewMsgReceived(msg, "", ""))
		numResumes++

		_, err := session.Resume(ctx, resume)
		require.NoError(t, err)

		if session.Status() == flows.SessionStatusFailed {
			break
		}
	}

	assert.Equal(t, 500, numResumes)
}

func TestMaxRunsPerSession(t *testing.T) {
	ctx := t.Context()
	_, session, _ := test.NewSessionBuilder().WithAssetsPath("../../test/testdata/runner/enter_flow_loop.json").WithFlow("0fcfcd7d-ae83-4bfa-b02c-23d5d9ce3e69").MustBuild()
	require.Equal(t, flows.SessionStatusWaiting, session.Status())

	numResumes := 0
	for {
		msg := core.NewMsgIn("tel:+593979123456", nil, "name", nil, "SMS1234", nil)
		resume := resumes.NewMsg(events.NewMsgReceived(msg, "", ""))
		numResumes++

		_, err := session.Resume(ctx, resume)
		require.NoError(t, err)

		if session.Status() == flows.SessionStatusFailed {
			break
		}
	}

	// each resume creates 2 new runs so we hit the limit of 500 runs after 250 resumes
	assert.Equal(t, 250, numResumes)
	assert.Equal(t, 500, len(session.Runs()))
}

func TestEngineErrors(t *testing.T) {
	ctx := t.Context()

	// create a completed session and try to resume it
	_, session, _ := test.NewSessionBuilder().WithAssetsPath("../../test/testdata/runner/empty.json").WithFlow("76f0a02f-3b75-4b86-9064-e9195e1b3a02").MustBuild()
	require.Equal(t, flows.SessionStatusCompleted, session.Status())

	_, err := session.Resume(ctx, nil)
	assert.EqualError(t, err, "only waiting sessions can be resumed")
	assert.Equal(t, engine.ErrorResumeNonWaitingSession, err.(*engine.Error).Code())

	// create a session which is waiting for a message and try to resume it with a dial
	_, session, _ = test.NewSessionBuilder().MustBuild()
	require.Equal(t, flows.SessionStatusWaiting, session.Status())

	_, err = session.Resume(ctx, resumes.NewDial(events.NewDialEnded(core.NewDial(core.DialStatusAnswered, 10))))
	assert.EqualError(t, err, "resume of type dial not accepted by wait of type msg")
	assert.Equal(t, engine.ErrorResumeRejectedByWait, err.(*engine.Error).Code())
}

func TestSessionCompact(t *testing.T) {
	_, session, _ := test.NewSessionBuilder().WithAssetsPath("../../test/testdata/runner/subflow_other.json").WithFlow("9e43da00-b2e5-450e-a351-0772f5469511").MustBuild()

	// resume twice so that the child run completes and the parent run is waiting
	session, _, err := test.ResumeSession(session, session.Assets(), "neither")
	require.NoError(t, err)
	session, _, err = test.ResumeSession(session, session.Assets(), "yes")
	require.NoError(t, err)

	require.Equal(t, flows.SessionStatusWaiting, session.Status())
	require.Equal(t, core.RunStatusWaiting, session.Runs()[0].Status())
	require.Equal(t, core.RunStatusCompleted, session.Runs()[1].Status())
	require.NotEmpty(t, session.Runs()[0].Path())
	require.NotEmpty(t, session.Runs()[1].Path())

	require.NotNil(t, session.Runs()[1].Locals())

	// give the exited run a webhook so we can check that it's cleared
	session.Runs()[1].SetWebhook(&flows.WebhookCall{Method: "GET", URL: "http://example.com", ResponseStatus: 200})
	require.NotNil(t, session.Runs()[1].Webhook())

	session.Compact()

	// waiting run keeps its path, exited run loses its path, locals and webhook
	assert.NotEmpty(t, session.Runs()[0].Path())
	assert.NotNil(t, session.Runs()[0].Locals())
	assert.Empty(t, session.Runs()[1].Path())
	assert.Nil(t, session.Runs()[1].Locals())
	assert.Nil(t, session.Runs()[1].Webhook())

	// and in the marshaled session, the exited run has no path key at all
	marshaled, err := jsonx.Marshal(session)
	require.NoError(t, err)

	envelope := &struct {
		Runs []map[string]json.RawMessage `json:"runs"`
	}{}
	jsonx.MustUnmarshal(marshaled, envelope)
	assert.Contains(t, envelope.Runs[0], "path")
	assert.NotContains(t, envelope.Runs[1], "path")

	// a compacted session can be reloaded and resumed to completion
	session, _, err = test.ResumeSession(session, session.Assets(), "never")
	require.NoError(t, err)
	session, _, err = test.ResumeSession(session, session.Assets(), "no")
	require.NoError(t, err)

	assert.Equal(t, flows.SessionStatusCompleted, session.Status())
	assert.Empty(t, session.Runs()[1].Path())
}
