package storage

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAnAddedAssistantIsReadBack(t *testing.T) {
	s := newTestStore(t)
	_, found, err := s.Agent("codex")
	require.NoError(t, err)
	assert.False(t, found)

	agent := Agent{ID: "codex", Source: AgentInstalled, Args: []string{}, AgreementVersion: "1", AgreementAt: 5}
	require.NoError(t, s.SaveAgent(agent))
	agent.Model, agent.ConsentVersion = "small", 1
	require.NoError(t, s.SaveAgent(agent))

	got, found, err := s.Agent("codex")
	require.NoError(t, err)
	assert.True(t, found)
	assert.Equal(t, agent, got)
}

func TestTheCallsOfARunAreReadInOrder(t *testing.T) {
	s := newTestStore(t)
	claude := turn(t, s, "claude")
	require.NoError(t, s.SaveAgentAction(claude.Run(), "photos.list", "run", 0, "ok"))
	require.NoError(t, s.SaveAgentAction(claude.Run(), "photo.view", "run", 1, "failed"))

	actions, err := s.AgentActions(claude.Run())
	require.NoError(t, err)
	require.Len(t, actions, 2)
	assert.Equal(t, "photos.list", actions[0].Action)
	assert.Equal(t, "failed", actions[1].Result)
}
