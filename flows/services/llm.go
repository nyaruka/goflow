// Package services defines the functions of the services that the engine can make requests of, and the form of their
// params and results. These are stored and queued, so they should only change in ways that older and newer code can
// both read.
package services

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/nyaruka/gocommon/jsonx"
	"github.com/nyaruka/goflow/assets"
	"github.com/nyaruka/goflow/core"
	"github.com/nyaruka/goflow/flows"
)

// LLM is the service of requests done by a model, identified by its UUID
const LLM = "llm"

// FunctionLLMGenerate is the function of requests done with a model's Generate method
const FunctionLLMGenerate = "generate"

// LLMGenerateParams are the params of a request to a model's Generate method
type LLMGenerateParams struct {
	Instructions string `json:"instructions"`
	Input        string `json:"input"`
	MaxTokens    int    `json:"max_tokens"`
}

// LLMGenerateResult is the result of a request to a model's Generate method
type LLMGenerateResult struct {
	Output string           `json:"output"`
	Tokens core.ModelTokens `json:"tokens"`
}

// NewLLMGenerate creates a request to the given model's Generate method
func NewLLMGenerate(model assets.ModelUUID, instructions, input string, maxTokens int) *flows.ServiceRequest {
	params := &LLMGenerateParams{Instructions: instructions, Input: input, MaxTokens: maxTokens}

	return &flows.ServiceRequest{Service: LLM, Ref: string(model), Function: FunctionLLMGenerate, Params: jsonx.MustMarshal(params)}
}

// ReadLLMGenerate reads the params of a request to a model's Generate method and the result of its response
func ReadLLMGenerate(request *flows.ServiceRequest, response *flows.ServiceResponse) (*LLMGenerateParams, *core.ModelResponse, error) {
	p := &LLMGenerateParams{}
	if err := json.Unmarshal(request.Params, p); err != nil {
		return nil, nil, fmt.Errorf("error reading params: %w", err)
	}

	r := &LLMGenerateResult{}
	if err := json.Unmarshal(response.Result, r); err != nil {
		return nil, nil, fmt.Errorf("error reading result: %w", err)
	}

	return p, &core.ModelResponse{Output: r.Output, Tokens: r.Tokens}, nil
}

// NewLLMClient returns a client which does llm requests with the given model service
func NewLLMClient(svc flows.ModelService) flows.ServiceClient {
	return &llmClient{svc: svc}
}

type llmClient struct {
	svc flows.ModelService
}

func (c *llmClient) Do(ctx context.Context, function string, params json.RawMessage) (json.RawMessage, error) {
	switch function {
	case FunctionLLMGenerate:
		p := &LLMGenerateParams{}
		if err := json.Unmarshal(params, p); err != nil {
			return nil, fmt.Errorf("error reading params: %w", err)
		}

		resp, err := c.svc.Generate(ctx, p.Instructions, p.Input, p.MaxTokens)
		if err != nil {
			return nil, err
		}

		return jsonx.Marshal(&LLMGenerateResult{Output: resp.Output, Tokens: resp.Tokens})
	}

	return nil, fmt.Errorf("no such function %s", function)
}
