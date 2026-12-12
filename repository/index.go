package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"strings"
)

// Index lists the packages a repository offers:
//
//	{
//	  "version": "2026.1",
//	  "packages": [{
//	    "id": "ds:author+slug",
//	    "type": "data source",              // "template", "data source" or "generator"
//	    "name": "Monsters",
//	    "description": "...",               // optional
//	    "version": "2026.1",                // optional, defaults to the index version
//	    "file": "packages/monsters.zip",    // relative to the index, in the format of the ZIP export
//	    "sha256": "<64 lowercase hex digits>",
//	    "bytes": 123456
//	  }]
//	}
//
// The repository URL can instead return a pointer document {"index": "v2/index.json"} that names the
// current index relative to itself, for example to publish versions under fixed paths. The pointer is
// followed once and must stay on the same origin. Files must lie below the directory of the index.
type Index struct {
	Version  string    `json:"version"`
	Packages []Package `json:"packages"`
	// URL is the URL of the index after following a pointer.
	URL string `json:"-"`
}

// Package is one archive of an index.
type Package struct {
	ID          string `json:"id"`
	Type        string `json:"type"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Version     string `json:"version,omitempty"`
	File        string `json:"file"`
	SHA256      string `json:"sha256"`
	Bytes       int64  `json:"bytes"`
}

var (
	sha256Pattern    = regexp.MustCompile(`^[0-9a-f]{64}$`)
	filePattern      = regexp.MustCompile(`^[A-Za-z0-9._~-]+(/[A-Za-z0-9._~-]+)*$`)
	packageIDPattern = regexp.MustCompile(`^(ds|tmpl|gen):[^+/\s]+\+[^+/\s]+$`)
	typePrefixes     = map[string]string{"template": "tmpl:", "data source": "ds:", "generator": "gen:"}
)

// FetchIndex loads the index of the repository.
func (c *Client) FetchIndex(ctx context.Context) (*Index, error) {
	u, err := url.Parse(c.repo.URL)
	if err != nil {
		return nil, fmt.Errorf("invalid repository URL")
	}

	for followed := false; ; followed = true {
		data, err := c.fetch(ctx, u, c.Limits.IndexBytes)
		if err != nil {
			return nil, err
		}

		var doc struct {
			Index    string          `json:"index"`
			Version  string          `json:"version"`
			Packages json.RawMessage `json:"packages"`
		}
		if err := json.Unmarshal(data, &doc); err != nil {
			return nil, fmt.Errorf("%s is not a package index: %s", displayURL(u), err.Error())
		}

		if doc.Packages == nil && doc.Index != "" && !followed {
			next, err := u.Parse(doc.Index)
			if err != nil || strings.ContainsAny(doc.Index, "?#\\") || origin(next) != origin(u) {
				return nil, fmt.Errorf("%s points to an index on another origin or an invalid URL", displayURL(u))
			}
			u = next
			continue
		}

		idx := &Index{Version: doc.Version, URL: u.String()}
		if doc.Packages == nil {
			return nil, fmt.Errorf("%s contains no package list", displayURL(u))
		}
		if err := json.Unmarshal(doc.Packages, &idx.Packages); err != nil {
			return nil, fmt.Errorf("%s contains an invalid package list: %s", displayURL(u), err.Error())
		}
		if err := idx.validate(c.Limits); err != nil {
			return nil, err
		}
		return idx, nil
	}
}

func (idx *Index) validate(limits Limits) error {
	seen := map[string]bool{}
	for i := range idx.Packages {
		p := &idx.Packages[i]
		prefix, ok := typePrefixes[p.Type]
		switch {
		case !ok:
			return fmt.Errorf("package %d has an unknown type %q", i+1, p.Type)
		case !packageIDPattern.MatchString(p.ID) || !strings.HasPrefix(p.ID, prefix):
			return fmt.Errorf("package %d has an invalid id %q", i+1, p.ID)
		case seen[p.ID]:
			return fmt.Errorf("package %s is listed twice", p.ID)
		case strings.TrimSpace(p.Name) == "":
			return fmt.Errorf("package %s has no name", p.ID)
		case !sha256Pattern.MatchString(p.SHA256):
			return fmt.Errorf("package %s has an invalid sha256", p.ID)
		case p.Bytes <= 0 || p.Bytes > limits.ArchiveBytes:
			return fmt.Errorf("package %s has a size outside of 1 to %d bytes", p.ID, limits.ArchiveBytes)
		}
		if _, err := idx.fileURL(*p); err != nil {
			return err
		}
		if p.Version == "" {
			p.Version = idx.Version
		}
		seen[p.ID] = true
	}
	return nil
}

// fileURL resolves the archive of p. Only plain relative paths below the directory of the index are
// accepted.
func (idx *Index) fileURL(p Package) (*url.URL, error) {
	base, err := url.Parse(idx.URL)
	if err != nil {
		return nil, err
	}
	invalid := fmt.Errorf("package %s: file %q must be a relative path below the index", p.ID, p.File)
	if !filePattern.MatchString(p.File) {
		return nil, invalid
	}
	for _, segment := range strings.Split(p.File, "/") {
		if segment == "." || segment == ".." {
			return nil, invalid
		}
	}
	dir := path.Dir(base.Path)
	if !strings.HasSuffix(dir, "/") {
		dir += "/"
	}
	u := base.ResolveReference(&url.URL{Path: p.File})
	if !strings.HasPrefix(u.Path, dir) || origin(u) != origin(base) {
		return nil, invalid
	}
	return u, nil
}

// Find returns the package with the given id.
func (idx *Index) Find(id string) (Package, bool) {
	for _, p := range idx.Packages {
		if p.ID == id {
			return p, true
		}
	}
	return Package{}, false
}
