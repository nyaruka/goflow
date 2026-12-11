package engine_test

import (
	"testing"

	"github.com/nyaruka/goflow/flows"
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

	svc, err := eng.Services().Model(gpt)
	require.NoError(t, err)

	// a call prepared by a model service is made by that model's service and parsed back by it
	request, err := svc.PrepareResponse("Translate to French", "Hello", 100)
	require.NoError(t, err)

	call := &flows.ServiceCall{Service: flows.ServiceLLM, Ref: string(gpt.UUID()), ServiceRequest: *request}

	result := flows.MakeServiceCall(ctx, eng.Services(), sa, call)
	assert.Equal(t, "", result.Error)

	resp, err := svc.ParseResponse(result.Response)
	require.NoError(t, err)
	assert.Equal(t, "H3110", resp.Output)

	// errors finding the service or making the call are part of the result
	result = flows.MakeServiceCall(ctx, eng.Services(), sa, &flows.ServiceCall{Service: "fax", ServiceRequest: *request})
	assert.Equal(t, "no such service fax", result.Error)

	result = flows.MakeServiceCall(ctx, eng.Services(), sa, &flows.ServiceCall{Service: flows.ServiceLLM, Ref: "653a3fa3-ff59-4a89-93c3-a8b9486ec479", ServiceRequest: *request})
	assert.Equal(t, "no such model 653a3fa3-ff59-4a89-93c3-a8b9486ec479", result.Error)

	result = flows.MakeServiceCall(ctx, eng.Services(), sa, &flows.ServiceCall{Service: flows.ServiceLLM, Ref: string(gpt.UUID()), ServiceRequest: flows.ServiceRequest{Function: "dance"}})
	assert.Equal(t, "no such function dance", result.Error)
}
