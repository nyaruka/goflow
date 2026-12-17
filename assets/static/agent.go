package static

import (
	"github.com/nyaruka/goflow/assets"
)

// Agent is a JSON serializable implementation of an agent asset
type Agent struct {
	UUID_  assets.AgentUUID       `json:"uuid"  validate:"required,uuid"`
	Name_  string                 `json:"name"`
	Model_ *assets.ModelReference `json:"model" validate:"required"`
}

// NewAgent creates a new agent
func NewAgent(uuid assets.AgentUUID, name string, model *assets.ModelReference) assets.Agent {
	return &Agent{
		UUID_:  uuid,
		Name_:  name,
		Model_: model,
	}
}

// UUID returns the UUID of this agent
func (a *Agent) UUID() assets.AgentUUID { return a.UUID_ }

// Name returns the name of this agent
func (a *Agent) Name() string { return a.Name_ }

// Model returns a reference to the model this agent uses
func (a *Agent) Model() *assets.ModelReference { return a.Model_ }
