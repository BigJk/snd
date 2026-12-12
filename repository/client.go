package repository

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Limits protect against oversized responses.
type Limits struct {
	IndexBytes        int64 // maximum size of an index or pointer document
	ArchiveBytes      int64 // maximum size of an archive (downloads are kept in memory)
	UncompressedBytes int64 // maximum uncompressed size of all files in an archive
	ArchiveFiles      int   // maximum number of files in an archive
}

// DefaultLimits are used by NewClient.
var DefaultLimits = Limits{
	IndexBytes:        8 << 20,
	ArchiveBytes:      256 << 20,
	UncompressedBytes: 1 << 30,
	ArchiveFiles:      10_000,
}

// Client sends the requests of one repository.
type Client struct {
	repo   Repository
	secret string
	origin string
	Limits Limits
	http   *http.Client
}

// NewClient creates a client. secret is the credential and empty for public repositories.
func NewClient(repo Repository, secret string) (*Client, error) {
	if err := repo.Validate(); err != nil {
		return nil, err
	}
	c := &Client{repo: repo, secret: secret, origin: repo.Origin(), Limits: DefaultLimits}
	c.http = &http.Client{Timeout: 10 * time.Minute, CheckRedirect: c.checkRedirect}
	return c, nil
}

// authorize adds the credential if req goes to the origin of the repository and removes it otherwise.
// It is called again for every redirect, because net/http copies custom headers to redirect targets.
func (c *Client) authorize(req *http.Request) {
	req.Header.Del("Authorization")
	if c.repo.Auth != nil && c.repo.Auth.Header != "" {
		req.Header.Del(c.repo.Auth.Header)
	}
	if c.repo.Auth == nil || c.secret == "" || origin(req.URL) != c.origin {
		return
	}
	switch c.repo.Auth.Scheme {
	case "bearer":
		req.Header.Set("Authorization", "Bearer "+c.secret)
	case "header":
		req.Header.Set(c.repo.Auth.Header, c.secret)
	case "basic":
		req.Header.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(c.repo.Auth.Username+":"+c.secret)))
	}
}

func (c *Client) checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 5 {
		return errors.New("too many redirects")
	}
	if !secureURL(req.URL) || (via[len(via)-1].URL.Scheme == "https" && req.URL.Scheme != "https") {
		return fmt.Errorf("refusing redirect to insecure URL %s", displayURL(req.URL))
	}
	c.authorize(req)
	return nil
}

// displayURL returns the URL without user info, query and fragment, so it can be shown in errors.
func displayURL(u *url.URL) string {
	return (&url.URL{Scheme: u.Scheme, Host: u.Host, Path: u.Path}).String()
}

// redact removes the credential from s, in case a server or error message repeats it.
func (c *Client) redact(s string) string {
	if c.secret != "" {
		s = strings.ReplaceAll(s, c.secret, "***")
	}
	return s
}

// fetch downloads u and fails if the response is larger than limit.
func (c *Client) fetch(ctx context.Context, u *url.URL, limit int64) ([]byte, error) {
	if !secureURL(u) {
		return nil, fmt.Errorf("refusing insecure URL %s", displayURL(u))
	}
	if c.repo.Auth != nil && c.secret == "" {
		return nil, fmt.Errorf("no credential is stored for %q, enter it in the repository settings", c.repo.Name)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("invalid URL %s", displayURL(u))
	}
	req.Header.Set("User-Agent", "SalesAndDungeons")
	c.authorize(req)

	resp, err := c.http.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return nil, fmt.Errorf("could not load %s: %s", displayURL(u), c.redact(err.Error()))
	}
	defer resp.Body.Close()

	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		if c.repo.Auth == nil {
			return nil, fmt.Errorf("%s requires a credential (HTTP %d)", resp.Request.URL.Host, resp.StatusCode)
		}
		return nil, fmt.Errorf("%s rejected the credential (HTTP %d)", resp.Request.URL.Host, resp.StatusCode)
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("could not load %s: HTTP %d", displayURL(resp.Request.URL), resp.StatusCode)
	case resp.ContentLength > limit:
		return nil, fmt.Errorf("%s is larger than %d bytes", displayURL(u), limit)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, fmt.Errorf("download of %s was interrupted: %s", displayURL(u), c.redact(err.Error()))
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%s is larger than %d bytes", displayURL(u), limit)
	}
	return data, nil
}
