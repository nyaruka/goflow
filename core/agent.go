package core

import (
	"github.com/nyaruka/goflow/assets"
)

// Agent represents an AI agent.
type Agent struct {
	assets.Agent
}

// NewAgent returns a new agent object from the given agent asset
func NewAgent(asset assets.Agent) *Agent {
	return &Agent{Agent: asset}
}

// Asset returns the underlying asset
func (a *Agent) Asset() assets.Agent { return a.Agent }

// Reference returns a reference to this agent
func (a *Agent) Reference() *assets.AgentReference {
	return assets.NewAgentReference(a.UUID(), a.Name())
}

// AgentAssets provides access to all agent assets
type AgentAssets struct {
	byUUID map[assets.AgentUUID]*Agent
}

// NewAgentAssets creates a new set of agent assets
func NewAgentAssets(agents []assets.Agent) *AgentAssets {
	s := &AgentAssets{
		byUUID: make(map[assets.AgentUUID]*Agent, len(agents)),
	}
	for _, asset := range agents {
		s.byUUID[asset.UUID()] = NewAgent(asset)
	}
	return s
}

// Get returns the agent with the given UUID
func (s *AgentAssets) Get(uuid assets.AgentUUID) *Agent {
	return s.byUUID[uuid]
}
