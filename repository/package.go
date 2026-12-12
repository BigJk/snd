package repository

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"

	"github.com/BigJk/snd/git"
	"github.com/BigJk/snd/imexport"
)

// Download downloads the archive of p and reads it with the importer of the manual ZIP import. The
// archive is kept in memory and never extracted to disk. It is rejected if its size or SHA-256 checksum
// don't match the index, if it expands to more than the limits allow or if it doesn't contain exactly
// the item the index announced, so a package can never overwrite other content.
func (c *Client) Download(ctx context.Context, idx *Index, p Package) (git.Package, error) {
	u, err := idx.fileURL(p)
	if err != nil {
		return git.Package{}, err
	}
	data, err := c.fetch(ctx, u, p.Bytes)
	if err != nil {
		return git.Package{}, err
	}
	if int64(len(data)) != p.Bytes {
		return git.Package{}, fmt.Errorf("%s: received %d bytes instead of %d, the download is incomplete or was modified", p.ID, len(data), p.Bytes)
	}
	if sum := sha256.Sum256(data); hex.EncodeToString(sum[:]) != p.SHA256 {
		return git.Package{}, fmt.Errorf("%s: the checksum doesn't match the index, the download was modified", p.ID)
	}
	if err := c.checkArchive(data); err != nil {
		return git.Package{}, fmt.Errorf("%s: %w", p.ID, err)
	}

	pkg := git.Package{Type: p.Type, Version: p.Version}
	var id string
	reader := bytes.NewReader(data)
	switch p.Type {
	case "template":
		tmpl, entries, err := imexport.ImportTemplateZIP(reader, reader.Size())
		if err != nil {
			return pkg, fmt.Errorf("%s: %w", p.ID, err)
		}
		pkg.Template, pkg.Entries, id = &tmpl, entries, tmpl.ID()
	case "data source":
		ds, entries, err := imexport.ImportSourceZIP(reader, reader.Size())
		if err != nil {
			return pkg, fmt.Errorf("%s: %w", p.ID, err)
		}
		pkg.DataSource, pkg.Entries, id = &ds, entries, ds.ID()
	case "generator":
		gen, err := imexport.ImportGeneratorZIP(reader, reader.Size())
		if err != nil {
			return pkg, fmt.Errorf("%s: %w", p.ID, err)
		}
		pkg.Generator, id = &gen, gen.ID()
	default:
		return pkg, fmt.Errorf("%s: unknown package type %q", p.ID, p.Type)
	}
	if id != p.ID {
		return pkg, fmt.Errorf("the archive contains %s instead of %s", id, p.ID)
	}
	return pkg, nil
}

// checkArchive measures the uncompressed size by decompressing, because the sizes in the ZIP headers
// can't be trusted.
func (c *Client) checkArchive(data []byte) error {
	r, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return fmt.Errorf("not a valid ZIP archive: %w", err)
	}
	if len(r.File) > c.Limits.ArchiveFiles {
		return fmt.Errorf("the archive contains more than %d files", c.Limits.ArchiveFiles)
	}
	var total int64
	for _, f := range r.File {
		rc, err := f.Open()
		if err != nil {
			return fmt.Errorf("invalid file %q in the archive: %w", f.Name, err)
		}
		n, err := io.Copy(io.Discard, io.LimitReader(rc, c.Limits.UncompressedBytes-total+1))
		rc.Close()
		if err != nil {
			return fmt.Errorf("invalid file %q in the archive: %w", f.Name, err)
		}
		if total += n; total > c.Limits.UncompressedBytes {
			return fmt.Errorf("the archive expands to more than %d bytes", c.Limits.UncompressedBytes)
		}
	}
	return nil
}
