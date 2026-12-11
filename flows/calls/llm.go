// Package calls defines the functions of the services that the engine can leave for the caller to make, and the form
// of their params and responses. These are stored and queued, so they should only change in ways that older and newer
// code can both read.
package calls

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/nyaruka/gocommon/jsonx"
	"github.com/nyaruka/goflow/assets"
	"github.com/nyaruka/goflow/core"
	"github.com/nyaruka/goflow/flows"
)

// ServiceLLM is the service of calls made by a model, identified by its UUID
const ServiceLLM = "llm"

// FunctionLLMGenerate is the function of calls to a model's Generate method
const FunctionLLMGenerate = "generate"

// LLMGenerateParams are the params of a call to a model's Generate method
type LLMGenerateParams struct {
	Instructions string `json:"instructions"`
	Input        string `json:"input"`
	MaxTokens    int    `json:"max_tokens"`
}

// LLMGenerateResponse is the response of a call to a model's Generate method
type LLMGenerateResponse struct {
	Output string           `json:"output"`
	Tokens core.ModelTokens `json:"tokens"`
}

// NewLLMGenerate creates a call to the given model's Generate method
func NewLLMGenerate(model assets.ModelUUID, instructions, input string, maxTokens int) *flows.ServiceCall {
	params := &LLMGenerateParams{Instructions: instructions, Input: input, MaxTokens: maxTokens}

	return &flows.ServiceCall{Service: ServiceLLM, Ref: string(model), Function: FunctionLLMGenerate, Params: jsonx.MustMarshal(params)}
}

// ReadLLMGenerate reads the response of a call to a model's Generate method
func ReadLLMGenerate(response json.RawMessage) (*core.ModelResponse, error) {
	r := &LLMGenerateResponse{}
	if err := json.Unmarshal(response, r); err != nil {
		return nil, fmt.Errorf("error reading response: %w", err)
	}
	return &core.ModelResponse{Output: r.Output, Tokens: r.Tokens}, nil
}

// NewLLMCaller returns a caller which makes llm calls with the given model service
func NewLLMCaller(svc flows.ModelService) flows.ServiceCaller {
	return &llmCaller{svc: svc}
}

type llmCaller struct {
	svc flows.ModelService
}

func (c *llmCaller) Call(ctx context.Context, function string, params json.RawMessage) (json.RawMessage, error) {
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

		return jsonx.Marshal(&LLMGenerateResponse{Output: resp.Output, Tokens: resp.Tokens})
	}

	return nil, fmt.Errorf("no such function %s", function)
}
