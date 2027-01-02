package llm

import (
	"bytes"
	"cullsnap/internal/logger"
	_ "embed"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"sync"
)

// The ways a key is sent.
const (
	AuthBearer = "bearer"
	AuthAPIKey = "api-key"
	// AuthXAPIKey is the x-api-key header of Anthropic's API. It is a value of a
	// profile only: a custom server can't choose it.
	AuthXAPIKey = "x-api-key"
)

// The forms of a picture in an OpenAI-compatible request.
const (
	PictureObject = "object"
	PictureString = "string"
)

// Why a model is suggested. It says what is known, price and size: nobody has
// compared how well the models judge photos.
const (
	WhyCheapest = "cheapest"
	WhyStronger = "stronger"
)

// ProfileCustom is the profile of a server whose address the person types.
const ProfileCustom = "custom"

// Suggestion is a model that a profile recommends.
type Suggestion struct {
	ID  string `json:"id"`
	Why string `json:"why"`
}

// Profile is what CullSnap knows about one provider. It is data: a new provider
// with a known adapter needs no code.
type Profile struct {
	ID           string  `json:"id"`
	Name         string  `json:"name"`
	Adapter      string  `json:"adapter"`
	BaseURL      string  `json:"baseURL"` // "" if typed in
	BaseURLFixed bool    `json:"baseURLFixed"`
	NeedsKey     bool    `json:"needsKey"`
	KeyPage      string  `json:"keyPage"`
	PrivacyPage  string  `json:"privacyPage"`
	Auth         string  `json:"auth"` // for custom the person may choose AuthAPIKey
	Dialect      Dialect `json:"dialect"`
	// ToolEffort is the effort with which some of the provider's models take
	// tools, if the test of tools is refused with another. "" for none.
	ToolEffort string `json:"toolEffort,omitempty"`
	Detail     string `json:"detail,omitempty"`
	// ChatAPI is "responses" where conversations with tools go over OpenAI's
	// Responses API instead of Chat Completions.
	ChatAPI     string         `json:"chatAPI,omitempty"`
	PictureForm string         `json:"pictureForm"`
	Body        map[string]any `json:"body,omitempty"` // merged into each request
	MaxPictures int            `json:"maxPictures"`
	Workers     int            `json:"workers"`
	Suggested   []Suggestion   `json:"suggested"`
	Notes       []string       `json:"notes,omitempty"` // keys of texts in the frontend
	// CostInUsage: each answer tells its cost in dollars as usage.cost.
	CostInUsage bool `json:"costInUsage,omitempty"`
	// SurchargePercent is what an account's settings can add to the listed price.
	SurchargePercent int `json:"surchargePercent,omitempty"`
	// ModelPrefix is cut from the ids of the model list.
	ModelPrefix string `json:"modelPrefix,omitempty"`
	// Tested is the date on which the provider was tried for real, or "": the
	// conformance suite with a real key, or a run in the app for a program of
	// one's own that takes none.
	Tested string `json:"tested"`
}

//go:embed profiles.json
var profilesJSON []byte

func parseProfiles(data []byte) ([]Profile, error) {
	var list []Profile
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&list); err != nil {
		return nil, fmt.Errorf("llm: bad profiles: %w", err)
	}
	return list, nil
}

var loadProfiles = sync.OnceValue(func() []Profile {
	list, err := parseProfiles(profilesJSON)
	if err != nil && logger.Log != nil {
		logger.Log.Error("llm: no profiles", "error", err)
	}
	return list
})

// clone keeps callers from changing the loaded profiles.
func (p Profile) clone() Profile {
	p.Body = maps.Clone(p.Body)
	p.Suggested = slices.Clone(p.Suggested)
	p.Notes = slices.Clone(p.Notes)
	return p
}

// Profiles returns all profiles, in the order of the file.
func Profiles() []Profile {
	list := loadProfiles()
	out := make([]Profile, len(list))
	for i := range list {
		out[i] = list[i].clone()
	}
	return out
}

// Offered returns the profiles that may be shown: all in a development build,
// else those that were tested with a real key, and custom.
func Offered(development bool) []Profile {
	return slices.DeleteFunc(Profiles(), func(p Profile) bool {
		return !development && p.Tested == "" && p.ID != ProfileCustom
	})
}

// ProfileByID returns the profile with that id.
func ProfileByID(id string) (Profile, bool) {
	list := loadProfiles()
	for i := range list {
		if list[i].ID == id {
			return list[i].clone(), true
		}
	}
	return Profile{}, false
}
