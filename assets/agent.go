package assets

import (
	"fmt"

	"github.com/nyaruka/gocommon/uuids"
)

// AgentUUID is the UUID of an agent
type AgentUUID uuids.UUID

// Agent is an AI agent which converses with contacts using a model.
//
//	{
//	  "uuid": "e5a6a9d4-4a1b-4e2f-9d6c-3f8e7b6a5c4d",
//	  "name": "Support Bot",
//	  "model": {"uuid": "00cc7310-4bb9-473f-851e-39b0880aad78", "name": "ChatGPT-4"}
//	}
//
// @asset agent
type Agent interface {
	UUID() AgentUUID
	Name() string
	Model() *ModelReference
}

// AgentReference is used to reference an agent
type AgentReference struct {
	UUID AgentUUID `json:"uuid" validate:"required,uuid"`
	Name string    `json:"name" validate:"max=64"`
}

// NewAgentReference creates a new agent reference with the given UUID and name
func NewAgentReference(uuid AgentUUID, name string) *AgentReference {
	return &AgentReference{UUID: uuid, Name: name}
}

// Type returns the name of the asset type
func (r *AgentReference) Type() string {
	return "agent"
}

// GenericUUID returns the untyped UUID
func (r *AgentReference) GenericUUID() uuids.UUID {
	return uuids.UUID(r.UUID)
}

// Identity returns the unique identity of the asset
func (r *AgentReference) Identity() string {
	return string(r.UUID)
}

// Variable returns whether this a variable (vs concrete) reference
func (r *AgentReference) Variable() bool {
	return false
}

func (r *AgentReference) String() string {
	return fmt.Sprintf("%s[uuid=%s,name=%s]", r.Type(), r.Identity(), r.Name)
}

var _ UUIDReference = (*AgentReference)(nil)
