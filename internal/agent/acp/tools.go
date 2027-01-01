package acp

import (
	"cullsnap/internal/agent"
	"encoding/json"
	"slices"
	"strings"

	sdk "github.com/coder/acp-go-sdk"
)

// server is the name CullSnap's tools have at an agent.
const server = "cullsnap"

// seen is what an update or a permission request tells about a tool call.
type seen struct {
	meta     sdk.Meta
	rawInput json.RawMessage
}

// call is what is known about one tool call of the agent's.
type call struct {
	title, kind, status string
	ours                bool
	harmless            bool
	asked               bool // the agent asked for permission
	reported            bool // the tripwire has looked at its end
}

// note takes what a call's update says. A call once recognised stays so.
func (c *call) note(rule agent.Recognise, ownTools []string, s seen) {
	switch rule {
	case agent.RecogniseClaude:
		var claude struct {
			ToolName string `json:"toolName"`
		}
		if s.meta.Get("claudeCode", &claude) == nil && claude.ToolName != "" {
			c.ours = strings.HasPrefix(claude.ToolName, "mcp__"+server+"__")
			c.harmless = slices.Contains(ownTools, claude.ToolName)
		}
	case agent.RecogniseCodex:
		if flag(s.meta, "is_mcp_tool_call") {
			var input struct {
				Server string `json:"server"`
				Tool   string `json:"tool"`
			}
			if json.Unmarshal(s.rawInput, &input) == nil {
				c.ours = input.Server == server
				// Codex reports its own tools for MCP resources as calls of a
				// server of its own. Its home is CullSnap's, so no server of the
				// person's can carry that name.
				if input.Server == "codex" {
					c.harmless = slices.Contains(ownTools, input.Tool)
				}
			}
		}
		// Codex's clock, which only waits.
		if slices.Contains(ownTools, "sleep") && c.kind == "other" && strings.HasPrefix(c.title, "Sleep ") {
			var input map[string]any
			if json.Unmarshal(s.rawInput, &input) == nil && len(input) == 1 && input["durationMs"] != nil {
				c.harmless = true
			}
		}
	}
}

// flag reads a switch of the agent's metadata; anything but true is false.
func flag(meta sdk.Meta, key string) bool {
	var on bool
	return meta.Get(key, &on) == nil && on
}

// permitted reports whether a permission request is for one of CullSnap's
// tools. It goes by what the agent's program says about the call, never by the
// title, which a model can write.
func permitted(rule agent.Recognise, c *call, request seen, requestMeta sdk.Meta) bool {
	switch rule {
	case agent.RecogniseClaude:
		return c.ours
	case agent.RecogniseGemini:
		var gemini struct {
			MCP struct {
				ServerName string `json:"server_name"`
			} `json:"mcp"`
		}
		return request.meta.Get("gemini-cli", &gemini) == nil && gemini.MCP.ServerName == server
	case agent.RecogniseCodex:
		return flag(requestMeta, "is_mcp_tool_approval") && c.ours
	}
	return false
}

// trips reports whether a call shows that the agent used a tool that is not
// CullSnap's: it ran, or it ended badly without ever having asked. A call that
// asked and was refused is what should happen.
func trips(rule agent.Recognise, c *call) bool {
	if rule == agent.RecogniseNothing || c.ours || c.harmless {
		return false
	}
	switch c.status {
	case "completed":
		return true
	case "failed":
		// A patch that Codex could not apply never reaches the question.
		return !c.asked && (rule != agent.RecogniseCodex || c.kind != "edit")
	}
	return false
}
