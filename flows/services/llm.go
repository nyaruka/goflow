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

const (
	// FunctionLLMGenerate is the function of requests done with a model's Generate method
	FunctionLLMGenerate = "generate"

	// FunctionLLMClassify is the function of requests done with a model's Classify method
	FunctionLLMClassify = "classify"
)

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

// LLMClassifyParams are the params of a request to a model's Classify method
type LLMClassifyParams struct {
	Input   string                   `json:"input"`
	Options []*core.ClassifierOption `json:"options"`
}

// LLMClassifyResult is the result of a request to a model's Classify method
type LLMClassifyResult struct {
	Option        string                    `json:"option"`
	Confidence    core.ClassifierConfidence `json:"confidence"`
	Probabilities map[string]float64        `json:"probabilities,omitempty"`
	Tokens        core.ModelTokens          `json:"tokens"`
}

// NewLLMGenerate creates a request to the given model's Generate method
func NewLLMGenerate(model assets.ModelUUID, instructions, input string, maxTokens int) *flows.ServiceRequest {
	params := &LLMGenerateParams{Instructions: instructions, Input: input, MaxTokens: maxTokens}

	return &flows.ServiceRequest{Service: LLM, Ref: string(model), Function: FunctionLLMGenerate, Params: jsonx.MustMarshal(params)}
}

// ReadLLMGenerate reads the params of a request to a model's Generate method and the result of its response
func ReadLLMGenerate(request *flows.ServiceRequest, response *flows.ServiceResponse) (*LLMGenerateParams, *core.ModelResponse, error) {
	p, err := readParams(request.Params, &LLMGenerateParams{})
	if err != nil {
		return nil, nil, err
	}
	r, err := readResult(response, &LLMGenerateResult{})
	if err != nil {
		return nil, nil, err
	}
	return p, &core.ModelResponse{Output: r.Output, Tokens: r.Tokens}, nil
}

// NewLLMClassify creates a request to the given model's Classify method
func NewLLMClassify(model assets.ModelUUID, input string, options []*core.ClassifierOption) *flows.ServiceRequest {
	params := &LLMClassifyParams{Input: input, Options: options}

	return &flows.ServiceRequest{Service: LLM, Ref: string(model), Function: FunctionLLMClassify, Params: jsonx.MustMarshal(params)}
}

// ReadLLMClassify reads the params of a request to a model's Classify method and the result of its response
func ReadLLMClassify(request *flows.ServiceRequest, response *flows.ServiceResponse) (*LLMClassifyParams, *core.Classification, error) {
	p, err := readParams(request.Params, &LLMClassifyParams{})
	if err != nil {
		return nil, nil, err
	}
	r, err := readResult(response, &LLMClassifyResult{})
	if err != nil {
		return nil, nil, err
	}
	return p, &core.Classification{Option: r.Option, Confidence: r.Confidence, Probabilities: r.Probabilities, Tokens: r.Tokens}, nil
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
		p, err := readParams(params, &LLMGenerateParams{})
		if err != nil {
			return nil, err
		}

		resp, err := c.svc.Generate(ctx, p.Instructions, p.Input, p.MaxTokens)
		if err != nil {
			return nil, err
		}

		return jsonx.Marshal(&LLMGenerateResult{Output: resp.Output, Tokens: resp.Tokens})

	case FunctionLLMClassify:
		p, err := readParams(params, &LLMClassifyParams{})
		if err != nil {
			return nil, err
		}

		cls, err := c.svc.Classify(ctx, p.Input, p.Options)
		if err != nil {
			return nil, err
		}

		return jsonx.Marshal(&LLMClassifyResult{Option: cls.Option, Confidence: cls.Confidence, Probabilities: cls.Probabilities, Tokens: cls.Tokens})
	}

	return nil, fmt.Errorf("no such function %s", function)
}
