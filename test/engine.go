package test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"text/template"

	"github.com/nyaruka/gocommon/httpx"
	"github.com/nyaruka/gocommon/jsonx"
	"github.com/nyaruka/gocommon/urns"
	"github.com/nyaruka/goflow/core"
	"github.com/nyaruka/goflow/flows"
	"github.com/nyaruka/goflow/flows/engine"
	"github.com/nyaruka/goflow/flows/requests"
	"github.com/nyaruka/goflow/services/webhooks"
	"github.com/nyaruka/goflow/test/services"
)

// NewEngine creates an engine instance for testing
func NewEngine() flows.Engine {
	return newEngine(http.DefaultClient)
}

// NewMockedEngine creates an engine instance for testing whose webhook calls are answered from the given mocks
func NewMockedEngine(mocks map[string][]*httpx.MockResponse) flows.Engine {
	client, _ := MockedHTTP(mocks)
	return newEngine(client)
}

// NewSuspendingEngine creates an engine instance for testing which suspends sessions at every service request, and
// whose webhook calls are answered from the given mocks
func NewSuspendingEngine(mocks map[string][]*httpx.MockResponse) flows.Engine {
	client, _ := MockedHTTP(mocks)
	return newBuilder(client).WithSuspendRequest(func(flows.Run, flows.ServiceRequest) bool { return true }).Build()
}

func newEngine(httpClient *http.Client) flows.Engine {
	return newBuilder(httpClient).Build()
}

func newBuilder(httpClient *http.Client) *engine.Builder {
	return engine.NewBuilder().
		WithHTTPClient(httpClient).
		WithMaxFieldChars(256).
		WithLLMPrompts(map[string]*template.Template{
			"categorize": template.Must(template.New("").Parse("Categorize the following text into one of the following: {{ .arg1 }}")),
		}).
		WithWebhookLimits(256*1024, 10000).
		WithWebhookServiceFactory(webhooks.NewServiceFactory(map[string]string{"User-Agent": "goflow-testing"}, []string{"graph.facebook.com"})).
		WithEmailServiceFactory(func(s flows.SessionAssets) (flows.EmailService, error) {
			return services.NewEmail(), nil
		}).
		WithModelServiceFactory(func(l *core.Model) (flows.ModelService, error) {
			return services.NewModel(), nil
		}).
		WithAirtimeServiceFactory(func(flows.SessionAssets) (flows.AirtimeService, error) {
			return services.NewAirtime("RWF"), nil
		}).
		WithCheckSendable(func(ctx context.Context, sa flows.SessionAssets, c *core.Contact, mc *core.MsgContent) (core.UnsendableReason, error) {
			return "", nil
		}).
		WithClaimURN(func(ctx context.Context, sa flows.SessionAssets, c *core.Contact, u urns.URN) (bool, error) {
			return !strings.Contains(u.Path(), "taken"), nil
		}).
		WithServiceRequestor(StoringRequestor)
}

// StoringRequestor makes requests as a host which stores them would, writing each request and its response as JSON
// and reading them back, so that tests prove real requests and responses can be stored
func StoringRequestor(ctx context.Context, svcs flows.Services, sa flows.SessionAssets, request flows.ServiceRequest) (any, error) {
	read, err := requests.Read(jsonx.MustMarshal(request))
	if err != nil {
		panic(fmt.Sprintf("error reading %s request: %s", request.Type(), err))
	}

	response := &flows.ServiceResponse{}
	result, err := read.Do(ctx, svcs, sa)
	if err != nil {
		response.Error = flows.AsServiceError(err)
	} else {
		response.Result = result
	}

	response, err = requests.ReadResponse(request, jsonx.MustMarshal(response))
	if err != nil {
		panic(fmt.Sprintf("error reading %s response: %s", request.Type(), err))
	}

	if response.Error != nil {
		return nil, response.Error
	}
	return response.Result, nil
}
