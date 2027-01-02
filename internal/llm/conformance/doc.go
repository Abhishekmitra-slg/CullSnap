// Package conformance tries each provider profile with a real key. It costs a few
// cents, runs only with the build tag "conformance" and by hand, and never in the
// checks of a pull request:
//
//	CULLSNAP_CONFORMANCE_OPENAI_KEY=… \
//	go test -tags conformance -count=1 -v ./internal/llm/conformance
//
// A profile is tried if its variable is set: CULLSNAP_CONFORMANCE_<ID>_KEY, with
// _<ID>_MODEL for another model than the profile's first suggestion. The custom
// profile needs CULLSNAP_CONFORMANCE_CUSTOM_URL and _CUSTOM_MODEL, and takes
// _CUSTOM_KEY. When every test of a profile has passed, set "tested" in
// llm/profiles.json to the date, by hand. LM Studio, which takes no key, was
// tried by runs in the app instead.
package conformance
