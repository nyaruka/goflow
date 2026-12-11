package engine

import (
	"errors"
	"fmt"

	"github.com/nyaruka/goflow/assets"
	"github.com/nyaruka/goflow/core"
	"github.com/nyaruka/goflow/flows"
	"github.com/nyaruka/goflow/flows/requests"
)

// EmailServiceFactory resolves a session to a email service
type EmailServiceFactory func(flows.SessionAssets) (flows.EmailService, error)

// WebhookServiceFactory resolves a session to a webhook service, using the engine's HTTP client and options
type WebhookServiceFactory func(flows.Engine, flows.SessionAssets) (flows.WebhookService, error)

// ModelServiceFactory resolves a model asset to a model service
type ModelServiceFactory func(*core.Model) (flows.ModelService, error)

// AirtimeServiceFactory resolves a session to an airtime service
type AirtimeServiceFactory func(flows.SessionAssets) (flows.AirtimeService, error)

type services struct {
	engine  flows.Engine
	email   EmailServiceFactory
	webhook WebhookServiceFactory
	model   ModelServiceFactory
	airtime AirtimeServiceFactory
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

func (s *services) Handler(sa flows.SessionAssets, request *flows.ServiceRequest) (flows.ServiceHandler, error) {
	switch request.Service {
	case requests.ServiceLLM:
		model := sa.Models().Get(assets.ModelUUID(request.Ref))
		if model == nil {
			return nil, fmt.Errorf("no such model %s", request.Ref)
		}
		svc, err := s.Model(model)
		if err != nil {
			return nil, err
		}
		return requests.NewLLMHandler(svc), nil
	}
	return nil, fmt.Errorf("no such service %s", request.Service)
}
