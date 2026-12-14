// Package requests defines the requests that the engine makes of services, and the results of their responses. These
// are stored and queued, so they should only change in ways that older and newer code can both read.
package requests

import (
	"encoding/json"
	"fmt"

	"github.com/nyaruka/goflow/flows"
	"github.com/nyaruka/goflow/utils"
)

var registeredTypes = map[string](func() flows.ServiceRequest){}

// registers a new type of request
func registerType(name string, initFunc func() flows.ServiceRequest) {
	registeredTypes[name] = initFunc
}

type baseRequest struct {
	Type_ string `json:"type" validate:"required"`
}

func newBaseRequest(typ string) baseRequest { return baseRequest{Type_: typ} }

// Type returns the type of this request
func (r *baseRequest) Type() string { return r.Type_ }

// Read reads a request from the given JSON
func Read(data []byte) (flows.ServiceRequest, error) {
	typeName, err := utils.ReadTypeFromJSON(data)
	if err != nil {
		return nil, err
	}

	f := registeredTypes[typeName]
	if f == nil {
		return nil, fmt.Errorf("unknown type: '%s'", typeName)
	}

	request := f()
	return request, utils.UnmarshalAndValidate(data, request)
}

// ReadResponse reads the response to the given request from the given JSON
func ReadResponse(request flows.ServiceRequest, data []byte) (*flows.ServiceResponse, error) {
	var e struct {
		Result    json.RawMessage     `json:"result"`
		Error     *flows.ServiceError `json:"error"`
		ElapsedMS int64               `json:"elapsed_ms"`
	}
	if err := json.Unmarshal(data, &e); err != nil {
		return nil, err
	}

	response := &flows.ServiceResponse{Error: e.Error, ElapsedMS: e.ElapsedMS}

	if len(e.Result) > 0 && string(e.Result) != "null" {
		result, err := request.ReadResult(e.Result)
		if err != nil {
			return nil, fmt.Errorf("error reading result of %s request: %w", request.Type(), err)
		}
		response.Result = result
	}

	return response, nil
}

func readResult[T any](data json.RawMessage) (any, error) {
	r := new(T)
	if err := json.Unmarshal(data, r); err != nil {
		return nil, err
	}
	return r, nil
}
