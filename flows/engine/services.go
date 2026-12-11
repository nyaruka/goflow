package engine

import (
	"errors"
	"fmt"

	"github.com/nyaruka/goflow/assets"
	"github.com/nyaruka/goflow/core"
	"github.com/nyaruka/goflow/flows"
	"github.com/nyaruka/goflow/flows/services"
)

// EmailServiceFactory resolves a session to a email service
type EmailServiceFactory func(flows.SessionAssets) (flows.EmailService, error)

// WebhookServiceFactory resolves a session to a webhook service, using the engine's HTTP client and options
type WebhookServiceFactory func(flows.Engine, flows.SessionAssets) (flows.WebhookService, error)

// ModelServiceFactory resolves a model asset to a model service
type ModelServiceFactory func(*core.Model) (flows.ModelService, error)

// AirtimeServiceFactory resolves a session to an airtime service
type AirtimeServiceFactory func(flows.SessionAssets) (flows.AirtimeService, error)

type engineServices struct {
	engine  flows.Engine
	email   EmailServiceFactory
	webhook WebhookServiceFactory
	model   ModelServiceFactory
	airtime AirtimeServiceFactory
}

func newEmptyServices() *engineServices {
	return &engineServices{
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

func (s *engineServices) Email(sa flows.SessionAssets) (flows.EmailService, error) {
	return s.email(sa)
}

func (s *engineServices) Webhook(sa flows.SessionAssets) (flows.WebhookService, error) {
	return s.webhook(s.engine, sa)
}

func (s *engineServices) Model(m *core.Model) (flows.ModelService, error) {
	return s.model(m)
}

func (s *engineServices) Airtime(sa flows.SessionAssets) (flows.AirtimeService, error) {
	return s.airtime(sa)
}

func (s *engineServices) Client(sa flows.SessionAssets, request *flows.ServiceRequest) (flows.ServiceClient, error) {
	switch request.Service {
	case services.LLM:
		model := sa.Models().Get(assets.ModelUUID(request.Ref))
		if model == nil {
			return nil, fmt.Errorf("no such model %s", request.Ref)
		}
		svc, err := s.Model(model)
		if err != nil {
			return nil, err
		}
		return services.NewLLMClient(svc), nil
	case services.Webhook:
		svc, err := s.Webhook(sa)
		if err != nil {
			return nil, err
		}
		return services.NewWebhookClient(svc), nil
	case services.Email:
		svc, err := s.Email(sa)
		if err != nil {
			return nil, err
		}
		return services.NewEmailClient(svc), nil
	case services.Airtime:
		svc, err := s.Airtime(sa)
		if err != nil {
			return nil, err
		}
		return services.NewAirtimeClient(svc), nil
	}
	return nil, fmt.Errorf("no such service %s", request.Service)
}
