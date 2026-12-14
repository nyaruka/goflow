package engine

import (
	"context"
	"errors"

	"github.com/nyaruka/gocommon/dates"
	"github.com/nyaruka/goflow/core"
	"github.com/nyaruka/goflow/flows"
)

// EmailServiceFactory resolves a session to a email service
type EmailServiceFactory func(flows.SessionAssets) (flows.EmailService, error)

// WebhookServiceFactory resolves a session to a webhook service, using the engine's HTTP client and options
type WebhookServiceFactory func(flows.Engine, flows.SessionAssets) (flows.WebhookService, error)

// ModelServiceFactory resolves a model asset to a model service
type ModelServiceFactory func(*core.Model) (flows.ModelService, error)

// AirtimeServiceFactory resolves a session to an airtime service
type AirtimeServiceFactory func(flows.SessionAssets) (flows.AirtimeService, error)

// ServiceRequestor makes the requests the engine prepares to the services they're for, and returns their results.
// Hosts can provide one to make requests the way they would if they were made somewhere other than the sprint. A result
// must be of the type the request's own Do returns, which is what requests.ReadResponse reads, since actions assert it.
type ServiceRequestor func(context.Context, flows.Services, flows.SessionAssets, flows.ServiceRequest) (any, error)

func makeServiceRequest(ctx context.Context, svcs flows.Services, sa flows.SessionAssets, request flows.ServiceRequest) (any, error) {
	return request.Do(ctx, svcs, sa)
}

type services struct {
	engine    flows.Engine
	email     EmailServiceFactory
	webhook   WebhookServiceFactory
	model     ModelServiceFactory
	airtime   AirtimeServiceFactory
	requestor ServiceRequestor
}

func newEmptyServices() *services {
	return &services{
		email: func(flows.SessionAssets) (flows.EmailService, error) {
			return nil, errors.New("no email service factory configured")
		},
		webhook: func(flows.Engine, flows.SessionAssets) (flows.WebhookService, error) {
			return nil, errors.New("no webhook service factory configured")
		},
		model: func(*core.Model) (flows.ModelService, error) {
			return nil, errors.New("no model service factory configured")
		},
		airtime: func(flows.SessionAssets) (flows.AirtimeService, error) {
			return nil, errors.New("no airtime service factory configured")
		},
		requestor: makeServiceRequest,
	}
}

func (s *services) Email(sa flows.SessionAssets) (flows.EmailService, error) {
	return s.email(sa)
}

func (s *services) Webhook(sa flows.SessionAssets) (flows.WebhookService, error) {
	return s.webhook(s.engine, sa)
}

func (s *services) Model(m *core.Model) (flows.ModelService, error) {
	return s.model(m)
}

func (s *services) Airtime(sa flows.SessionAssets) (flows.AirtimeService, error) {
	return s.airtime(sa)
}

func (s *services) Do(ctx context.Context, sa flows.SessionAssets, request flows.ServiceRequest) *flows.ServiceResponse {
	start := dates.Now()

	result, err := s.requestor(ctx, s, sa, request)
	if err != nil {
		return &flows.ServiceResponse{Error: flows.AsServiceError(err), ElapsedMS: dates.Since(start).Milliseconds()}
	}

	return &flows.ServiceResponse{Result: result, ElapsedMS: dates.Since(start).Milliseconds()}
}
