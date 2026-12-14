package requests

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/nyaruka/goflow/assets"
	"github.com/nyaruka/goflow/core"
	"github.com/nyaruka/goflow/flows"
)

func init() {
	registerType(TypeModelGenerate, func() flows.ServiceRequest { return &ModelGenerate{} })
	registerType(TypeModelClassify, func() flows.ServiceRequest { return &ModelClassify{} })
}

// TypeModelGenerate is the type of a request to generate output with a model
const TypeModelGenerate string = "model_generate"

// ModelGenerate is a request to generate output with a model. Its result is a *core.ModelResponse.
type ModelGenerate struct {
	baseRequest

	Model        *assets.ModelReference `json:"model"         validate:"required"`
	Instructions string                 `json:"instructions"`
	Input        string                 `json:"input"`
	MaxTokens    int                    `json:"max_tokens"`
}

// NewModelGenerate creates a new request to generate output with the given model
func NewModelGenerate(model *assets.ModelReference, instructions, input string, maxTokens int) *ModelGenerate {
	return &ModelGenerate{
		baseRequest:  newBaseRequest(TypeModelGenerate),
		Model:        model,
		Instructions: instructions,
		Input:        input,
		MaxTokens:    maxTokens,
	}
}

// Do does this request with the service of its model
func (r *ModelGenerate) Do(ctx context.Context, svcs flows.Services, sa flows.SessionAssets) (any, error) {
	svc, err := modelService(svcs, sa, r.Model)
	if err != nil {
		return nil, err
	}
	resp, err := svc.Generate(ctx, r.Instructions, r.Input, r.MaxTokens)
	if err != nil {
		return nil, err
	}
	return resp, nil
}

// ReadResult reads the result of a response to this request
func (r *ModelGenerate) ReadResult(data json.RawMessage) (any, error) {
	return readResult[core.ModelResponse](data)
}

// TypeModelClassify is the type of a request to classify input with a model
const TypeModelClassify string = "model_classify"

// ModelClassify is a request to classify input with a model. Its result is a *core.Classification.
type ModelClassify struct {
	baseRequest

	Model   *assets.ModelReference   `json:"model"   validate:"required"`
	Input   string                   `json:"input"`
	Options []*core.ClassifierOption `json:"options"`
}

// NewModelClassify creates a new request to classify input as one of the given options with the given model
func NewModelClassify(model *assets.ModelReference, input string, options []*core.ClassifierOption) *ModelClassify {
	return &ModelClassify{
		baseRequest: newBaseRequest(TypeModelClassify),
		Model:       model,
		Input:       input,
		Options:     options,
	}
}

// Do does this request with the service of its model
func (r *ModelClassify) Do(ctx context.Context, svcs flows.Services, sa flows.SessionAssets) (any, error) {
	svc, err := modelService(svcs, sa, r.Model)
	if err != nil {
		return nil, err
	}
	cls, err := svc.Classify(ctx, r.Input, r.Options)
	if err != nil {
		return nil, err
	}
	return cls, nil
}

// ReadResult reads the result of a response to this request
func (r *ModelClassify) ReadResult(data json.RawMessage) (any, error) {
	return readResult[core.Classification](data)
}

func modelService(svcs flows.Services, sa flows.SessionAssets, ref *assets.ModelReference) (flows.ModelService, error) {
	model := sa.Models().Get(ref.UUID)
	if model == nil {
		return nil, fmt.Errorf("no such model %s", ref.UUID)
	}
	return svcs.Model(model)
}
