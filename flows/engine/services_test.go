package engine_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/nyaruka/gocommon/jsonx"
	"github.com/nyaruka/goflow/flows"
	"github.com/nyaruka/goflow/flows/engine"
	"github.com/nyaruka/goflow/flows/services"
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

	// a request is done by the service of the model it's for, and its result read back by the engine
	request := services.NewLLMGenerate(gpt.UUID(), "Translate to French", "Hello", 100)
	test.AssertEqualJSON(t, []byte(`{
		"service": "llm",
		"ref": "14115c03-b4c5-49e2-b9ac-390c43e9d7ce",
		"function": "generate",
		"params": {"instructions": "Translate to French", "input": "Hello", "max_tokens": 100}
	}`), jsonx.MustMarshal(request))

	response := flows.DoServiceRequest(ctx, eng.Services(), sa, request)
	assert.Nil(t, response.Error)
	test.AssertEqualJSON(t, []byte(`{"output": "H3110", "tokens": {"input": 45, "output": 78}}`), response.Result)

	params, resp, err := services.ReadLLMGenerate(request, response)
	require.NoError(t, err)
	assert.Equal(t, "Translate to French", params.Instructions)
	assert.Equal(t, "H3110", resp.Output)

	_, _, err = services.ReadLLMGenerate(request, &flows.ServiceResponse{Result: []byte(`"nonsense"`)})
	assert.EqualError(t, err, "error reading result: json: cannot unmarshal string into Go value of type services.LLMGenerateResult")

	// errors finding the service or doing the request are part of the response
	response = flows.DoServiceRequest(ctx, eng.Services(), sa, &flows.ServiceRequest{Service: "fax"})
	assert.Equal(t, &flows.ServiceError{Text: "no such service fax"}, response.Error)

	response = flows.DoServiceRequest(ctx, eng.Services(), sa, services.NewLLMGenerate("653a3fa3-ff59-4a89-93c3-a8b9486ec479", "Summarize", "Hello", 100))
	assert.Equal(t, &flows.ServiceError{Text: "no such model 653a3fa3-ff59-4a89-93c3-a8b9486ec479"}, response.Error)

	response = flows.DoServiceRequest(ctx, eng.Services(), sa, &flows.ServiceRequest{Service: services.LLM, Ref: string(gpt.UUID()), Function: "dance"})
	assert.Equal(t, &flows.ServiceError{Text: "no such function dance"}, response.Error)

	response = flows.DoServiceRequest(ctx, eng.Services(), sa, &flows.ServiceRequest{Service: services.LLM, Ref: string(gpt.UUID()), Function: "generate", Params: []byte(`[]`)})
	assert.Equal(t, &flows.ServiceError{Text: "error reading params: json: cannot unmarshal array into Go value of type services.LLMGenerateParams"}, response.Error)

	// as are errors from the service itself
	response = flows.DoServiceRequest(ctx, eng.Services(), sa, services.NewLLMGenerate(gpt.UUID(), "Translate to Spanish", "error", 100))
	assert.NotNil(t, response.Error)
}

func TestServiceErrors(t *testing.T) {
	err := flows.NewServiceError("Webhook calls to example.com are not allowed", "url:blocked", "hostname", "example.com")
	assert.Equal(t, "Webhook calls to example.com are not allowed", err.Error())
	test.AssertEqualJSON(t, []byte(`{"text": "Webhook calls to example.com are not allowed", "code": "url:blocked", "extra": {"hostname": "example.com"}}`), jsonx.MustMarshal(err))

	// a service error keeps its code and extra, even when wrapped
	assert.Equal(t, err, flows.AsServiceError(fmt.Errorf("calling: %w", err)))

	// any other error just has its text
	assert.Equal(t, &flows.ServiceError{Text: "boom"}, flows.AsServiceError(errors.New("boom")))
}
