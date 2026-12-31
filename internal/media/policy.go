package media

import (
	"net/http"
	"net/url"
	"strings"
)

// ContentSecurityPolicy returns the policy of the window's page. Script in the page
// can call every bound method of the app, so only the app's own script files may
// run, and the page may reach nothing but the app and the media server at mediaURL.
// The exceptions are the pictures of the contributors in About, which come from
// GitHub. Styles may be inline: React and the component library set them so.
//
// "wails:" names the scheme the app is served under on macOS and Linux, for web
// views that do not take such a scheme to be 'self'.
func ContentSecurityPolicy(mediaURL string) string {
	// Only the origin: the address also carries the server's secret.
	server := ""
	if u, err := url.Parse(mediaURL); err == nil && u.Scheme != "" && u.Host != "" {
		server = " " + u.Scheme + "://" + u.Host
	}
	const app = "'self' wails:"
	media := "'none'"
	if server != "" {
		media = strings.TrimSpace(server)
	}
	return strings.Join([]string{
		"default-src 'none'",
		"script-src " + app,
		"style-src " + app + " 'unsafe-inline'",
		"img-src " + app + " data: https://github.com https://avatars.githubusercontent.com" + server,
		"media-src " + media,
		"font-src " + app,
		"connect-src " + app + server,
		"object-src 'none'",
		"frame-src 'none'",
		"base-uri 'none'",
		"form-action 'none'",
	}, "; ")
}

// PolicyMiddleware adds the content security policy to everything the app's asset
// server answers with.
func PolicyMiddleware(mediaURL string) func(http.Handler) http.Handler {
	policy := ContentSecurityPolicy(mediaURL)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Security-Policy", policy)
			next.ServeHTTP(w, r)
		})
	}
}
