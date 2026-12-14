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
	"github.com/nyaruka/goflow/assets"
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

func newEngine(httpClient *http.Client) flows.Engine {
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
		Build()
}

// MakeRequests makes each service request the given session is suspended at, as a host which stores them would, and
// continues the session with its response, until it's no longer suspended. Each request and response is written as
// JSON and read back, and so is the session while the request is made, so that tests prove they can all be stored. It
// returns the session as read back, and the given sprint joined with the parts which followed it.
func MakeRequests(ctx context.Context, session flows.Session, sprint flows.Sprint) (flows.Session, flows.Sprint, error) {
	for session.PendingRequest() != nil {
		var err error
		session, err = session.Engine().ReadSession(session.Assets(), jsonx.MustMarshal(session), session.Environment(), session.Contact(), session.Call(), assets.IgnoreMissing)
		if err != nil {
			return nil, nil, fmt.Errorf("error reading suspended session: %w", err)
		}

		pending := session.PendingRequest()

		request, err := requests.Read(jsonx.MustMarshal(pending.Request))
		if err != nil {
			return nil, nil, fmt.Errorf("error reading %s request: %w", pending.Request.Type(), err)
		}

		response, err := requests.ReadResponse(request, jsonx.MustMarshal(session.Engine().Services().Do(ctx, session.Assets(), request)))
		if err != nil {
			return nil, nil, fmt.Errorf("error reading %s response: %w", request.Type(), err)
		}

		next, err := session.Respond(ctx, pending.UUID, response)
		if err != nil {
			return nil, nil, err
		}

		sprint = engine.JoinSprints(sprint, next)
	}
	return session, sprint, nil
}
