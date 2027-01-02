package catalog

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func valid() Catalog {
	sha256 := strings.Repeat("ab", 32)
	return Catalog{
		Nodes: map[string]map[string]File{"26.0.0": {"linux/amd64": {
			URL: "https://nodejs.org/dist/v26.0.0/node.tar.gz", Member: "node/bin/node", SHA256: sha256,
		}}},
		Agents: []Agent{{
			ID: "codex", Name: "Codex", Publisher: "OpenAI", License: "Apache-2.0",
			Agreement: Agreement{Version: "1", Text: "licence", Summary: "s", Links: []Link{{Title: "Terms", URL: "https://openai.com/terms"}}},
			Manual:    Manual{Command: "npm install -g codex"},
			Install: Install{Version: "2.0.0", Kind: KindNPM, Node: "26.0.0", Platforms: map[string]Platform{"linux/amd64": {
				Tree:     sha256,
				Packages: []Package{{Path: "node_modules/a", URL: "https://registry.npmjs.org/a.tgz", SHA512: strings.Repeat("cd", 64)}},
			}}},
			Launch: Launch{Entry: "node_modules/a/index.js"},
			SignIn: SignIn{Kind: "agent", AuthMethods: []string{"x"}},
		}},
	}
}

func parse(t *testing.T, c Catalog) error {
	t.Helper()
	data, err := json.Marshal(c)
	require.NoError(t, err)
	_, err = Parse(data)
	return err
}

func TestParseAccepts(t *testing.T) {
	data, err := json.Marshal(valid())
	require.NoError(t, err)
	c, err := Parse(data)
	require.NoError(t, err)
	a, ok := c.Agent("codex")
	assert.True(t, ok)
	assert.Equal(t, "Codex", a.Name)
	_, ok = c.Agent("other")
	assert.False(t, ok)
}

func TestParseRefuses(t *testing.T) {
	platform := func(c *Catalog, change func(*Platform)) {
		p := c.Agents[0].Install.Platforms["linux/amd64"]
		change(&p)
		c.Agents[0].Install.Platforms["linux/amd64"] = p
	}
	address := func(to string) func(*Catalog) {
		return func(c *Catalog) { platform(c, func(p *Platform) { p.Packages[0].URL = to }) }
	}
	folder := func(to string) func(*Catalog) {
		return func(c *Catalog) { platform(c, func(p *Platform) { p.Packages[0].Path = to }) }
	}
	tests := map[string]func(*Catalog){
		"plain http":           address("http://registry.npmjs.org/a.tgz"),
		"unknown host":         address("https://example.com/a.tgz"),
		"lookalike host":       address("https://registry.npmjs.org.example.com/a.tgz"),
		"other port":           address("https://registry.npmjs.org:8443/a.tgz"),
		"user in address":      address("https://x@registry.npmjs.org/a.tgz"),
		"folder above":         folder("../a"),
		"folder above, hidden": folder("a/../../b"),
		"absolute folder":      folder("/etc"),
		"drive":                folder("C:/a"),
		"backslash":            folder(`a\..\..\b`),
		"entry above":          func(c *Catalog) { c.Agents[0].Launch.Entry = "../node" },
		"lockdown file above":  func(c *Catalog) { c.Agents[0].Lockdown.Files = map[string]string{"../x": ""} },
		"short digest":         func(c *Catalog) { platform(c, func(p *Platform) { p.Packages[0].SHA512 = "abcd" }) },
		"no tree digest":       func(c *Catalog) { platform(c, func(p *Platform) { p.Tree = "" }) },
		"wrong sort of digest": func(c *Catalog) { platform(c, func(p *Platform) { p.Packages[0].SHA256 = strings.Repeat("a", 64) }) },
		"same folder twice":    func(c *Catalog) { platform(c, func(p *Platform) { p.Packages = append(p.Packages, p.Packages[0]) }) },
		"no packages":          func(c *Catalog) { platform(c, func(p *Platform) { p.Packages = nil }) },
		"unpinned node":        func(c *Catalog) { c.Agents[0].Install.Node = "1.0.0" },
		"id with a path":       func(c *Catalog) { c.Agents[0].ID = "../codex" },
		"version with a path":  func(c *Catalog) { c.Agents[0].Install.Version = "1/.." },
		"listed twice":         func(c *Catalog) { c.Agents = append(c.Agents, c.Agents[0]) },
		"no agreement":         func(c *Catalog) { c.Agents[0].Agreement.Version = "" },
		"no licence text":      func(c *Catalog) { c.Agents[0].Agreement.Text = "" },
		"no sign-in method":    func(c *Catalog) { c.Agents[0].SignIn.AuthMethods = nil },
		"key without variable": func(c *Catalog) { c.Agents[0].SignIn = SignIn{Kind: "env", AuthMethods: []string{"x"}} },
		"unknown platform":     func(c *Catalog) { c.Agents[0].Install.Platforms["plan9/386"] = Platform{} },
	}
	for name, change := range tests {
		t.Run(name, func(t *testing.T) {
			c := valid()
			change(&c)
			assert.Error(t, parse(t, c))
		})
	}
}

func TestParseRefusesUnknownAndTrailingData(t *testing.T) {
	_, err := Parse([]byte(`{"agents":[],"hold":true}`))
	assert.ErrorContains(t, err, "unknown field")
	_, err = Parse([]byte(`{"agents":[]}{}`))
	assert.ErrorContains(t, err, "after its end")
}

// The setup sheet says what a program can still do. Without the sentence it
// would promise more than the switching off holds.
func TestEveryLockedDownAgentSaysWhatItCanStillDo(t *testing.T) {
	c, err := Default()
	require.NoError(t, err)
	for i := range c.Agents {
		if c.Agents[i].Lockdown.Recognise != "" {
			assert.NotEmpty(t, c.Agents[i].Lockdown.CanStill, c.Agents[i].ID)
		}
	}
}
