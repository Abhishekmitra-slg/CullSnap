package llm

import "time"

// SetLimits shortens a client's waits.
func SetLimits(c *Client, stall, total time.Duration) { c.stall, c.total = stall, total }

// AsRemote gives a client the stall limit of a provider elsewhere: a test server
// is on this computer.
func AsRemote(c *Client) { c.local = false }

// AllowPlain is the dialer's rule for unencrypted connections.
var AllowPlain = allowPlain

// ProbePicture is the drawing that the test sends.
var ProbePicture = probePicture

// ParseProfiles, ProfilesJSON, PerToken, ParsePrices and PricesJSON are for the
// tests of the bundled files.
var (
	ParseProfiles = parseProfiles
	ProfilesJSON  = profilesJSON
	ParsePrices   = func() (int, error) {
		t, err := parsePrices(pricesJSON)
		return len(t.models), err
	}
)

// SetRandom replaces the random part of a gate's waits.
func SetRandom(g *Gate, random func() float64) { g.random = random }
