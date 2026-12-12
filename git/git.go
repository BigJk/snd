package git

import (
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/go-git/go-git/v5/plumbing/transport/client"
	githttp "github.com/go-git/go-git/v5/plumbing/transport/http"
)

func init() {
	// set an 10-second timeout for http/https git operations.
	customClient := &http.Client{
		Timeout:       10 * time.Second,
		CheckRedirect: checkRedirect,
	}

	client.InstallProtocol("https", githttp.NewClient(customClient))
	client.InstallProtocol("http", githttp.NewClient(customClient))
}

// checkRedirect refuses redirects from https to http and drops the credential of private
// repositories when a redirect leaves the origin of the first request.
func checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("stopped after 10 redirects")
	}
	if via[len(via)-1].URL.Scheme == "https" && req.URL.Scheme != "https" {
		return fmt.Errorf("refusing redirect from https to %s", req.URL.Scheme)
	}
	if origin(req.URL) != origin(via[0].URL) {
		req.Header.Del("Authorization")
	}
	return nil
}
