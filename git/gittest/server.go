// Package gittest serves local git repositories over the smart http protocol for tests.
package gittest

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"

	"github.com/go-git/go-git/v5/plumbing/format/pktline"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"
	"github.com/go-git/go-git/v5/plumbing/transport"
	"github.com/go-git/go-git/v5/plumbing/transport/server"
)

// Server serves the repository in a local directory (read only, clone and fetch).
type Server struct {
	*httptest.Server
	// Authorized decides whether a request may access the repository. nil allows every request.
	Authorized func(r *http.Request) bool
}

// NewServer starts a server for the git repository (with a work tree) in dir. Its clone URL is
// Server.URL.
func NewServer(dir string) *Server {
	s := &Server{}
	// The default server loads the repository from the local path of the endpoint.
	ep, _ := transport.NewEndpoint(filepath.Join(dir, ".git"))
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.Authorized != nil && !s.Authorized(r) {
			w.Header().Set("WWW-Authenticate", `Basic realm="test"`)
			http.Error(w, "authentication required", http.StatusUnauthorized)
			return
		}
		session, err := server.DefaultServer.NewUploadPackSession(ep, nil)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		defer session.Close()

		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/info/refs"):
			refs, err := session.AdvertisedReferencesContext(r.Context())
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			refs.Prefix = [][]byte{[]byte("# service=git-upload-pack"), pktline.Flush}
			w.Header().Set("Content-Type", "application/x-git-upload-pack-advertisement")
			_ = refs.Encode(w)
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/git-upload-pack"):
			req := packp.NewUploadPackRequest()
			if err := req.UploadRequest.Decode(r.Body); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			res, err := session.UploadPack(r.Context(), req)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			w.Header().Set("Content-Type", "application/x-git-upload-pack-result")
			_ = res.Encode(w)
		default:
			http.NotFound(w, r)
		}
	}))
	return s
}
