package engine_test

import (
	"testing"

	"github.com/nyaruka/gocommon/jsonx"
	"github.com/nyaruka/goflow/flows"
	"github.com/nyaruka/goflow/flows/calls"
	"github.com/nyaruka/goflow/flows/engine"
	"github.com/nyaruka/goflow/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEmptyServices(t *testing.T) {
	// default engine configation provides no services for anything
	eng := engine.NewBuilder().Build()

	webhookSvc, err := eng.Services().Webhook(nil)
	assert.EqualError(t, err, "no webhook service factory configured")
	assert.Nil(t, webhookSvc)

	modelSvc, err := eng.Services().Model(nil)
	assert.EqualError(t, err, "no model service factory configured")
	assert.Nil(t, modelSvc)

	airtimeSvc, err := eng.Services().Airtime(nil)
	assert.EqualError(t, err, "no airtime service factory configured")
	assert.Nil(t, airtimeSvc)
}

func TestServiceCalls(t *testing.T) {
	ctx := t.Context()
	sa, _, _ := test.NewSessionBuilder().MustBuild()
	eng := test.NewEngine()

	gpt := sa.Models().Get("14115c03-b4c5-49e2-b9ac-390c43e9d7ce")
	require.NotNil(t, gpt)

	// a call is made by the service of the model it's for, and its response read back by the engine
	call := calls.NewLLMGenerate(gpt.UUID(), "Translate to French", "Hello", 100)
	test.AssertEqualJSON(t, []byte(`{
		"service": "llm",
		"ref": "14115c03-b4c5-49e2-b9ac-390c43e9d7ce",
		"function": "generate",
		"params": {"instructions": "Translate to French", "input": "Hello", "max_tokens": 100}
	}`), jsonx.MustMarshal(call))

	result := flows.MakeServiceCall(ctx, eng.Services(), sa, call)
	assert.Equal(t, "", result.Error)
	test.AssertEqualJSON(t, []byte(`{"output": "H3110", "tokens": {"input": 45, "output": 78}}`), result.Response)

	resp, err := calls.ReadLLMGenerate(result.Response)
	require.NoError(t, err)
	assert.Equal(t, "H3110", resp.Output)

	_, err = calls.ReadLLMGenerate([]byte(`"nonsense"`))
	assert.EqualError(t, err, "error reading response: json: cannot unmarshal string into Go value of type calls.LLMGenerateResponse")

	// errors finding the service or making the call are part of the result
	result = flows.MakeServiceCall(ctx, eng.Services(), sa, &flows.ServiceCall{Service: "fax"})
	assert.Equal(t, "no such service fax", result.Error)

	result = flows.MakeServiceCall(ctx, eng.Services(), sa, calls.NewLLMGenerate("653a3fa3-ff59-4a89-93c3-a8b9486ec479", "Summarize", "Hello", 100))
	assert.Equal(t, "no such model 653a3fa3-ff59-4a89-93c3-a8b9486ec479", result.Error)

	result = flows.MakeServiceCall(ctx, eng.Services(), sa, &flows.ServiceCall{Service: calls.ServiceLLM, Ref: string(gpt.UUID()), Function: "dance"})
	assert.Equal(t, "no such function dance", result.Error)

	result = flows.MakeServiceCall(ctx, eng.Services(), sa, &flows.ServiceCall{Service: calls.ServiceLLM, Ref: string(gpt.UUID()), Function: "generate", Params: []byte(`[]`)})
	assert.Equal(t, "error reading params: json: cannot unmarshal array into Go value of type calls.LLMGenerateParams", result.Error)

	// as are errors from the service itself
	result = flows.MakeServiceCall(ctx, eng.Services(), sa, calls.NewLLMGenerate(gpt.UUID(), "Translate to Spanish", "error", 100))
	assert.NotEqual(t, "", result.Error)
}
