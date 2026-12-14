package engine_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/nyaruka/gocommon/jsonx"
	"github.com/nyaruka/goflow/assets"
	"github.com/nyaruka/goflow/core"
	"github.com/nyaruka/goflow/flows"
	"github.com/nyaruka/goflow/flows/engine"
	"github.com/nyaruka/goflow/flows/requests"
	"github.com/nyaruka/goflow/test"
	"github.com/nyaruka/goflow/test/services"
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

	// a request is done by the service it's for
	response := eng.Services().Do(ctx, sa, requests.NewModelGenerate(gpt.Reference(), "Translate to French", "Hello", 100))
	assert.Nil(t, response.Error)
	assert.Equal(t, &core.ModelResponse{Output: "H3110", Tokens: core.ModelTokens{Input: 45, Output: 78}}, response.Result)

	// errors finding the service or doing the request are part of the response
	response = eng.Services().Do(ctx, sa, requests.NewModelGenerate(assets.NewModelReference("653a3fa3-ff59-4a89-93c3-a8b9486ec479", "Gone"), "Summarize", "Hello", 100))
	assert.Equal(t, &flows.ServiceError{Text: "no such model 653a3fa3-ff59-4a89-93c3-a8b9486ec479"}, response.Error)
	assert.Nil(t, response.Result)

	response = engine.NewBuilder().Build().Services().Do(ctx, sa, requests.NewEmailSend([]string{"bob@example.com"}, "Hi", "Hello"))
	assert.Equal(t, &flows.ServiceError{Text: "no email service factory configured"}, response.Error)

	// as are errors from the service itself
	response = eng.Services().Do(ctx, sa, requests.NewModelGenerate(gpt.Reference(), "Translate to Spanish", "error", 100))
	assert.NotNil(t, response.Error)
}

func TestServiceRequestor(t *testing.T) {
	ctx := t.Context()
	sa, _, _ := test.NewSessionBuilder().MustBuild()

	var done []flows.ServiceRequest

	// a host can make requests itself, here by recording them and then doing them as the engine would
	eng := engine.NewBuilder().
		WithModelServiceFactory(func(m *core.Model) (flows.ModelService, error) { return services.NewModel(), nil }).
		WithServiceRequestor(func(ctx context.Context, svcs flows.Services, sa flows.SessionAssets, r flows.ServiceRequest) (any, error) {
			done = append(done, r)
			return r.Do(ctx, svcs, sa)
		}).
		Build()

	gpt := sa.Models().Get("14115c03-b4c5-49e2-b9ac-390c43e9d7ce")
	request := requests.NewModelGenerate(gpt.Reference(), "Translate to French", "Hello", 100)

	response := eng.Services().Do(ctx, sa, request)
	assert.Nil(t, response.Error)
	assert.Equal(t, &core.ModelResponse{Output: "H3110", Tokens: core.ModelTokens{Input: 45, Output: 78}}, response.Result)
	assert.Equal(t, []flows.ServiceRequest{request}, done)

	// and an error from making a request is part of its response, keeping the code of a service error
	eng = engine.NewBuilder().
		WithServiceRequestor(func(ctx context.Context, svcs flows.Services, sa flows.SessionAssets, r flows.ServiceRequest) (any, error) {
			return nil, fmt.Errorf("queueing: %w", flows.NewServiceError("queue is full", "queue:full"))
		}).
		Build()

	response = eng.Services().Do(ctx, sa, request)
	assert.Equal(t, flows.NewServiceError("queue is full", "queue:full"), response.Error)
	assert.Nil(t, response.Result)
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
