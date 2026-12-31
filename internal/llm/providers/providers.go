// Package providers puts llm and its adapters together.
package providers

import (
	"cullsnap/internal/llm"
	"cullsnap/internal/llm/openaicompat"
	"errors"
	"fmt"
)

// ErrFixedAddress means that a profile's key was to be sent to another address
// than the profile's own.
var ErrFixedAddress = errors.New("providers: the address of this provider can't be changed")

// New returns the provider for e, by the adapter that its profile names.
func New(e llm.Endpoint) (llm.Provider, error) {
	if e.Profile.BaseURLFixed && e.BaseURL != e.Profile.BaseURL {
		return nil, ErrFixedAddress
	}
	if e.Profile.Adapter != openaicompat.Adapter {
		return nil, fmt.Errorf("providers: no adapter %q", e.Profile.Adapter)
	}
	p, err := openaicompat.New(e)
	if err != nil {
		return nil, err
	}
	return p, nil
}
