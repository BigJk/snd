// Package repository installs S&D packages from HTTP package repositories.
//
// A repository is a JSON index (see Index) that lists ZIP archives in the format of the manual ZIP
// import together with their size and SHA-256 checksum. Repositories can be public or require a
// credential. The credential is never part of the repository configuration: it is kept in the
// platform's credential store (see package secrets) and only sent to the origin of the repository URL.
package repository

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// Repository is the configuration of a package repository.
type Repository struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Type is empty for an HTTP package repository or "git" for a git repository in the format of the
	// workshop, which is cloned over https.
	Type string `json:"type,omitempty"`
	// URL of the index, or of a pointer document that names the current index (see Index). For git
	// repositories, the clone URL.
	URL  string `json:"url"`
	Auth *Auth  `json:"auth,omitempty"`
}

// IsGit reports whether r is a git repository.
func (r Repository) IsGit() bool {
	return r.Type == "git"
}

// Auth describes how the credential of a repository is sent. The credential itself is stored
// separately and is only sent to the origin (scheme, host and port) of the repository URL.
type Auth struct {
	// Scheme is "bearer" (Authorization: Bearer <credential>), "header" (<Header>: <credential>) or
	// "basic" (Authorization: Basic base64(<Username>:<credential>)).
	Scheme   string `json:"scheme"`
	Header   string `json:"header,omitempty"`
	Username string `json:"username,omitempty"`
}

var (
	idPattern         = regexp.MustCompile(`^[a-z0-9]{6,32}$`)
	headerNamePattern = regexp.MustCompile("^[A-Za-z0-9!#$%&'*+.^_`|~-]{1,64}$")
	// Headers that would change the meaning of the request.
	forbiddenHeaders = []string{"host", "content-length", "content-type", "cookie", "transfer-encoding", "connection", "proxy-authorization"}
)

func isLoopback(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// secureURL reports whether u may be requested: https, or http on a loopback host for local mirrors.
func secureURL(u *url.URL) bool {
	return u.Scheme == "https" || (u.Scheme == "http" && isLoopback(u.Hostname()))
}

// Validate checks the configuration and removes fields the authentication scheme does not use.
func (r *Repository) Validate() error {
	if !idPattern.MatchString(r.ID) {
		return errors.New("invalid repository id")
	}
	r.Name = strings.TrimSpace(r.Name)
	if r.Name == "" {
		return errors.New("the repository needs a name")
	}
	if r.Type != "" && r.Type != "git" {
		return fmt.Errorf("unknown repository type %q", r.Type)
	}
	r.URL = strings.TrimSpace(r.URL)
	u, err := url.Parse(r.URL)
	if err != nil || u.Host == "" || u.Fragment != "" {
		return errors.New("the repository URL must be an absolute https URL")
	}
	if u.User != nil {
		return errors.New("the repository URL must not contain a user name or password, enter the credential separately")
	}
	if !secureURL(u) {
		return errors.New("the repository URL must use https (http is only allowed for localhost)")
	}
	if r.Auth == nil {
		return nil
	}

	switch r.Auth.Scheme {
	case "bearer":
		r.Auth.Header, r.Auth.Username = "", ""
	case "header":
		r.Auth.Username = ""
		if r.IsGit() {
			// Redirects would keep a custom header, so git only supports the Authorization header.
			return errors.New("git repositories support a bearer token or a user name and password")
		}
		if !headerNamePattern.MatchString(r.Auth.Header) || slices.Contains(forbiddenHeaders, strings.ToLower(r.Auth.Header)) {
			return fmt.Errorf("invalid header name %q", r.Auth.Header)
		}
	case "basic":
		r.Auth.Header = ""
		if r.Auth.Username == "" || strings.Contains(r.Auth.Username, ":") {
			return errors.New("basic authentication needs a user name without ':'")
		}
	default:
		return fmt.Errorf("unknown authentication scheme %q", r.Auth.Scheme)
	}
	return nil
}

// Origin returns scheme://host[:port] of the repository URL. The credential is only sent there.
func (r Repository) Origin() string {
	u, err := url.Parse(r.URL)
	if err != nil {
		return ""
	}
	return origin(u)
}

func origin(u *url.URL) string {
	return strings.ToLower(u.Scheme + "://" + u.Host)
}

// CredentialRef returns the name of the repository's credential in the credential store, or "" if the
// repository is public. It changes whenever the URL or the way the credential is sent changes, so a
// stored credential is only used for the configuration it was entered for. Otherwise anyone who can
// edit the repository, for example through the local API, could point it at other content on the same
// server and have it fetched with the user's credential.
func (r Repository) CredentialRef() string {
	if r.Auth == nil {
		return ""
	}
	data, _ := json.Marshal([]string{r.Type, r.URL, r.Auth.Scheme, strings.ToLower(r.Auth.Header), r.Auth.Username})
	sum := sha256.Sum256(data)
	return "repository/" + r.ID + "/" + hex.EncodeToString(sum[:8])
}
