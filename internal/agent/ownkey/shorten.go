package ownkey

import (
	"cullsnap/internal/llm"
	"fmt"
	"maps"
	"slices"
	"strings"
)

const (
	// messageBytes allows for what a provider adds around each message.
	messageBytes = 32
	// keptMessages are never shortened: the newest part of the conversation.
	keptMessages = 6
	shownNote    = "A picture was shown here."
)

// window is the input that a conversation has to stay within.
func (c *conversation) window() int64 {
	if c.config.Price.MaxInput > 0 {
		return c.config.Price.MaxInput
	}
	return defaultWindow
}

// bound is the most input tokens the next request can have: what the request
// before it was billed for, plus a token for each byte added since, as no
// tokenizer makes more, and what the tested picture took, and a quarter, for each
// picture. After a change of the earlier part everything is counted by bytes.
func (c *conversation) bound(tools []llm.ToolSpec) int64 {
	if c.billed > 0 && c.counted <= len(c.messages) {
		return c.billed + c.size(c.messages[c.counted:])
	}
	total := int64(len(instructions))
	for _, tool := range tools {
		total += int64(len(tool.Name)+len(tool.Description)+len(tool.Schema)) + messageBytes
	}
	return total + c.size(c.messages)
}

func (c *conversation) size(messages []llm.Message) int64 {
	picture := c.config.PictureTokens + (c.config.PictureTokens+3)/4
	var total int64
	for i := range messages {
		m := &messages[i]
		total += int64(len(m.Text)+len(m.Extra)+len(m.CallID)+messageBytes) + int64(len(m.Pictures))*picture
		for _, call := range m.Calls {
			total += int64(len(call.ID) + len(call.Name) + len(call.Arguments) + len(call.Extra))
		}
	}
	return total
}

// shorten keeps the conversation within target: first older pictures become a
// note, then the oldest messages become a list of the tools that were called. It
// is done in one go, so that what a provider keeps of the earlier part stays
// useful between two of them.
func (c *conversation) shorten(tools []llm.ToolSpec, target int64) {
	if c.bound(tools) <= target {
		return
	}
	c.billed, c.counted = 0, 0
	changed := false
	for i := range c.messages[:max(len(c.messages)-keptMessages, 0)] {
		m := &c.messages[i]
		if len(m.Pictures) > 0 {
			m.Pictures, m.Text = nil, strings.TrimSpace(m.Text+"\n"+shownNote)
			changed = true
		}
	}
	if c.bound(tools) > target {
		changed = c.summarise() || changed
	}
	if changed {
		// A provider's sealed thoughts belong to the words before them as they
		// were, so they can't go back once those have changed.
		for i := range c.messages {
			c.messages[i].Extra = nil
		}
	}
}

// summarise replaces the older messages with one that names what was called. The
// cut never falls between a call and its result.
func (c *conversation) summarise() bool {
	cut := len(c.messages) - keptMessages
	for cut > 0 && c.messages[cut].Role == llm.RoleTool {
		cut--
	}
	if cut <= 1 {
		return false
	}
	calls := map[string]int{}
	var asked []string
	for _, m := range c.messages[:cut] {
		if m.Role == llm.RoleUser {
			asked = append(asked, firstRunes(m.Text, 200))
		}
		for _, call := range m.Calls {
			calls[call.Name]++
		}
	}
	text := "From CullSnap, not from the person: the start of this conversation was left out to save room."
	if len(asked) > 0 {
		text += "\nThe person had written: " + strings.Join(asked, " / ")
	}
	for _, name := range slices.Sorted(maps.Keys(calls)) {
		text += fmt.Sprintf("\nYou had called %s %d times.", name, calls[name])
	}
	c.messages = append([]llm.Message{{Role: llm.RoleUser, Text: text}}, c.messages[cut:]...)
	return true
}

func firstRunes(text string, most int) string {
	runes := []rune(text)
	return string(runes[:min(len(runes), most)])
}
