package engine_test

import (
	"testing"

	"github.com/nyaruka/gocommon/jsonx"
	"github.com/nyaruka/goflow/flows"
	"github.com/nyaruka/goflow/flows/engine"
	"github.com/nyaruka/goflow/flows/requests"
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

func TestServiceRequests(t *testing.T) {
	ctx := t.Context()
	sa, _, _ := test.NewSessionBuilder().MustBuild()
	eng := test.NewEngine()

	gpt := sa.Models().Get("14115c03-b4c5-49e2-b9ac-390c43e9d7ce")
	require.NotNil(t, gpt)

	// a request is handled by the service of the model it's for, and its result read back by the engine
	request := requests.NewLLMGenerate(gpt.UUID(), "Translate to French", "Hello", 100)
	test.AssertEqualJSON(t, []byte(`{
		"service": "llm",
		"ref": "14115c03-b4c5-49e2-b9ac-390c43e9d7ce",
		"function": "generate",
		"params": {"instructions": "Translate to French", "input": "Hello", "max_tokens": 100}
	}`), jsonx.MustMarshal(request))

	response := flows.HandleServiceRequest(ctx, eng.Services(), sa, request)
	assert.Equal(t, "", response.Error)
	test.AssertEqualJSON(t, []byte(`{"output": "H3110", "tokens": {"input": 45, "output": 78}}`), response.Result)

	params, resp, err := requests.ReadLLMGenerate(request, response)
	require.NoError(t, err)
	assert.Equal(t, "Translate to French", params.Instructions)
	assert.Equal(t, "H3110", resp.Output)

	_, _, err = requests.ReadLLMGenerate(request, &flows.ServiceResponse{Result: []byte(`"nonsense"`)})
	assert.EqualError(t, err, "error reading result: json: cannot unmarshal string into Go value of type requests.LLMGenerateResult")

	// errors finding the service or handling the request are part of the response
	response = flows.HandleServiceRequest(ctx, eng.Services(), sa, &flows.ServiceRequest{Service: "fax"})
	assert.Equal(t, "no such service fax", response.Error)

	response = flows.HandleServiceRequest(ctx, eng.Services(), sa, requests.NewLLMGenerate("653a3fa3-ff59-4a89-93c3-a8b9486ec479", "Summarize", "Hello", 100))
	assert.Equal(t, "no such model 653a3fa3-ff59-4a89-93c3-a8b9486ec479", response.Error)

	response = flows.HandleServiceRequest(ctx, eng.Services(), sa, &flows.ServiceRequest{Service: requests.ServiceLLM, Ref: string(gpt.UUID()), Function: "dance"})
	assert.Equal(t, "no such function dance", response.Error)

	response = flows.HandleServiceRequest(ctx, eng.Services(), sa, &flows.ServiceRequest{Service: requests.ServiceLLM, Ref: string(gpt.UUID()), Function: "generate", Params: []byte(`[]`)})
	assert.Equal(t, "error reading params: json: cannot unmarshal array into Go value of type requests.LLMGenerateParams", response.Error)

	// as are errors from the service itself
	response = flows.HandleServiceRequest(ctx, eng.Services(), sa, requests.NewLLMGenerate(gpt.UUID(), "Translate to Spanish", "error", 100))
	assert.NotEqual(t, "", response.Error)
}
