// Package services defines the functions of the services that the engine can make requests of, and the form of their
// params and results. These are stored and queued, so they should only change in ways that older and newer code can
// both read.
package services

import (
	"encoding/json"
	"fmt"

	"github.com/nyaruka/goflow/flows"
)

func readParams[T any](params json.RawMessage, p *T) (*T, error) {
	if err := json.Unmarshal(params, p); err != nil {
		return nil, fmt.Errorf("error reading params: %w", err)
	}
	return p, nil
}

func readResult[T any](response *flows.ServiceResponse, r *T) (*T, error) {
	if err := json.Unmarshal(response.Result, r); err != nil {
		return nil, fmt.Errorf("error reading result: %w", err)
	}
	return r, nil
}
