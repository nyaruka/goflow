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

// FunctionResponse is the function of calls prepared by PrepareResponse
const FunctionResponse = "response"

// Responder is the part of a model service which these defaults delegate to
type Responder interface {
	Response(ctx context.Context, instructions, input string, maxTokens int) (*core.ModelResponse, error)
}

type responseParams struct {
	Instructions string `json:"instructions"`
	Input        string `json:"input"`
	MaxTokens    int    `json:"max_tokens"`
}

type responseResponse struct {
	Output string           `json:"output"`
	Tokens core.ModelTokens `json:"tokens"`
}

// PrepareResponse prepares a call which Call makes with the service's Response method
func PrepareResponse(instructions, input string, maxTokens int) (*flows.ServiceRequest, error) {
	params := &responseParams{Instructions: instructions, Input: input, MaxTokens: maxTokens}
	return &flows.ServiceRequest{Function: FunctionResponse, Params: jsonx.MustMarshal(params)}, nil
}

// Call makes a call prepared by PrepareResponse with the given service
func Call(ctx context.Context, svc Responder, function string, params json.RawMessage) (json.RawMessage, error) {
	if function != FunctionResponse {
		return nil, fmt.Errorf("no such function %s", function)
	}

	p := &responseParams{}
	if err := json.Unmarshal(params, p); err != nil {
		return nil, fmt.Errorf("error reading params: %w", err)
	}

	resp, err := svc.Response(ctx, p.Instructions, p.Input, p.MaxTokens)
	if err != nil {
		return nil, err
	}

	return jsonx.Marshal(&responseResponse{Output: resp.Output, Tokens: resp.Tokens})
}

// ParseResponse reads the response of a call made by Call
func ParseResponse(response json.RawMessage) (*core.ModelResponse, error) {
	r := &responseResponse{}
	if err := json.Unmarshal(response, r); err != nil {
		return nil, fmt.Errorf("error reading response: %w", err)
	}
	return &core.ModelResponse{Output: r.Output, Tokens: r.Tokens}, nil
}
