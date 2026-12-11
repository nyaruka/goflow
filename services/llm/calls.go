// Package llm has a default form for the prepared calls of model services, which services that only need to delegate
// to their own methods can use instead of defining their own.
package llm

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/nyaruka/gocommon/jsonx"
	"github.com/nyaruka/goflow/core"
	"github.com/nyaruka/goflow/flows"
)

// FunctionGenerate is the function of calls prepared by PrepareGenerate
const FunctionGenerate = "generate"

// Generator is the part of a model service which these defaults delegate to
type Generator interface {
	Generate(ctx context.Context, instructions, input string, maxTokens int) (*core.ModelResponse, error)
}

type generateParams struct {
	Instructions string `json:"instructions"`
	Input        string `json:"input"`
	MaxTokens    int    `json:"max_tokens"`
}

type generateResponse struct {
	Output string           `json:"output"`
	Tokens core.ModelTokens `json:"tokens"`
}

// PrepareGenerate prepares a call which Call makes with the service's Generate method
func PrepareGenerate(instructions, input string, maxTokens int) (*flows.ServiceRequest, error) {
	params := &generateParams{Instructions: instructions, Input: input, MaxTokens: maxTokens}
	return &flows.ServiceRequest{Function: FunctionGenerate, Params: jsonx.MustMarshal(params)}, nil
}

// Call makes a call prepared by PrepareGenerate with the given service
func Call(ctx context.Context, svc Generator, function string, params json.RawMessage) (json.RawMessage, error) {
	if function != FunctionGenerate {
		return nil, fmt.Errorf("no such function %s", function)
	}

	p := &generateParams{}
	if err := json.Unmarshal(params, p); err != nil {
		return nil, fmt.Errorf("error reading params: %w", err)
	}

	resp, err := svc.Generate(ctx, p.Instructions, p.Input, p.MaxTokens)
	if err != nil {
		return nil, err
	}

	return jsonx.Marshal(&generateResponse{Output: resp.Output, Tokens: resp.Tokens})
}

// ParseGenerate reads the response of a call made by Call
func ParseGenerate(response json.RawMessage) (*core.ModelResponse, error) {
	r := &generateResponse{}
	if err := json.Unmarshal(response, r); err != nil {
		return nil, fmt.Errorf("error reading response: %w", err)
	}
	return &core.ModelResponse{Output: r.Output, Tokens: r.Tokens}, nil
}
