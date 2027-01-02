package app

import (
	"cullsnap/internal/llm"
	"cullsnap/internal/trace"
)

// providerMaker is the provider of a paid run, as it was at the estimate. The
// company that gets the photos is not named for a model on the person's own
// computer or network, nor for an address that they typed in themselves.
func providerMaker(t *cloudTicket, profile llm.Profile) trace.Source {
	source := trace.Source{Kind: trace.KindProvider, Ref: t.provider.ID, Name: t.provider.Name, Model: t.provider.Model}
	if !profile.BaseURLFixed || addressOf(&t.provider, profile).Local() {
		return source
	}
	source.SendsTo = profile.Name
	return source
}
