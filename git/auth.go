package git

import (
	"encoding/base64"
	"net/http"
	"net/url"
	"strings"
)

// OriginAuth authenticates git requests over http(s), but only those that go to Origin
// (scheme://host[:port]). go-git keeps using the auth of a session after the server redirected it to
// another host, so its BasicAuth and TokenAuth could send the credential there.
type OriginAuth struct {
	Origin string
	// Scheme is "basic" or "bearer".
	Scheme   string
	Username string
	Secret   string
}

func origin(u *url.URL) string {
	return strings.ToLower(u.Scheme + "://" + u.Host)
}

func (a *OriginAuth) Name() string {
	return "http-" + a.Scheme
}

// String describes the auth without the secret, because go-git may show it in messages.
func (a *OriginAuth) String() string {
	return a.Name() + " for " + a.Origin
}

func (a *OriginAuth) SetAuth(r *http.Request) {
	if a == nil || a.Secret == "" || origin(r.URL) != strings.ToLower(a.Origin) {
		return
	}
	switch a.Scheme {
	case "basic":
		r.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(a.Username+":"+a.Secret)))
	case "bearer":
		r.Header.Set("Authorization", "Bearer "+a.Secret)
	}
}
