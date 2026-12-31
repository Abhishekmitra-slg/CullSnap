package llm

import (
	"errors"
	"net/netip"
	"net/url"
	"strings"
)

// The reasons for which a base URL is refused. They never repeat the URL, which
// can hold something secret.
var (
	ErrBaseURL  = errors.New("llm: the address must be like https://host/path, without user name, query or fragment")
	ErrNeedsTLS = errors.New("llm: http:// is only for this computer, or for your network if you allow it")
)

// CheckBaseURL checks the address of a provider and returns it without a final
// slash. Only https is accepted, and http for this computer; plainHTTP allows
// http elsewhere, where the transport still refuses any public address.
func CheckBaseURL(raw string, plainHTTP bool) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", ErrBaseURL
	}
	if u.Scheme != "https" && u.Scheme != "http" || u.Opaque != "" || u.Hostname() == "" ||
		u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(raw, "#") {
		return "", ErrBaseURL
	}
	if u.Scheme == "http" && !plainHTTP && !isLoopbackHost(u.Hostname()) {
		return "", ErrNeedsTLS
	}
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawPath = strings.TrimRight(u.RawPath, "/")
	return u.String(), nil
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	addr, err := netip.ParseAddr(host)
	return err == nil && addr.Unmap().IsLoopback()
}

// Local reports whether the endpoint is on this computer, or reached over http in
// the person's network. Such use costs nothing and has no limit.
func (e Endpoint) Local() bool {
	u, err := url.Parse(e.BaseURL)
	if err != nil {
		return false
	}
	return isLoopbackHost(u.Hostname()) || u.Scheme == "http" && e.PlainHTTP
}

// SameOrigin reports whether u has the scheme, host and port of the base URL. An
// adapter adds the key only to a request for which it does.
func (e Endpoint) SameOrigin(u *url.URL) bool {
	base, err := url.Parse(e.BaseURL)
	return err == nil && u != nil && u.User == nil && u.Scheme == base.Scheme && strings.EqualFold(u.Host, base.Host)
}
