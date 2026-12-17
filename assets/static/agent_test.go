package static_test

import (
	"testing"

	"github.com/nyaruka/goflow/assets"
	"github.com/nyaruka/goflow/assets/static"

	"github.com/stretchr/testify/assert"
)

func TestAgent(t *testing.T) {
	model := assets.NewModelReference("ae823e89-b0cc-40eb-a711-b8700fe34882", "GPT-4")
	agent := static.NewAgent(
		assets.AgentUUID("e5a6a9d4-4a1b-4e2f-9d6c-3f8e7b6a5c4d"),
		"Support Bot",
		model,
	)
	assert.Equal(t, assets.AgentUUID("e5a6a9d4-4a1b-4e2f-9d6c-3f8e7b6a5c4d"), agent.UUID())
	assert.Equal(t, "Support Bot", agent.Name())
	assert.Equal(t, model, agent.Model())
}
