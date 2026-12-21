package github

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/url"
	"strings"

	"go.farcloser.world/fragglerock"
)

// File is a file of a repository, at one commit.
type File struct {
	Path string
	// SHA is the blob's.
	SHA     string
	Content []byte
}

// Entry is what a directory holds under one name.
type Entry struct {
	Name string `json:"name"`
	Path string `json:"path"`
	// Type is "file", "dir", "symlink" or "submodule".
	Type string `json:"type"`
}

// at is the path of what a tree holds at a path, and the query that names
// the commit: a ref that is "" is the default branch.
func at(owner, repo, path, ref string) ([]string, url.Values) {
	under := []string{"contents"}
	if path != "" {
		under = append(under, steps(path)...)
	}

	if ref == "" {
		return within(owner, repo, under...), nil
	}

	return within(owner, repo, under...), url.Values{"ref": {ref}}
}

// File returns the file at the path, as it is at the ref: a branch, a tag
// or a commit, and the default branch when it is "". The error of a path
// that names nothing there matches fragglerock.ErrNotFound; one that names
// what is no file, a directory or a submodule, is
// fragglerock.ErrUnexpected, and so is a file of more than 1 MB, which
// GitHub does not give this way.
func (r *Reader) File(ctx context.Context, owner, repo, path, ref string) (*File, error) {
	var got struct {
		Type     string `json:"type"`
		Encoding string `json:"encoding"`
		Path     string `json:"path"`
		SHA      string `json:"sha"`
		Content  string `json:"content"`
	}

	// With no path the request would be for the root of the tree.
	if path == "" {
		return nil, fmt.Errorf("%w: %s: no path of a file in %s/%s", fragglerock.ErrInvalid, vendor, owner, repo)
	}

	segments, query := at(owner, repo, path, ref)

	if _, err := r.reads.Get(ctx, segments, query, &got); err != nil {
		return nil, err
	}

	said := strings.Join(segments, "/")

	switch {
	case got.Type != "file":
		return nil, fmt.Errorf(
			"%w: %s: GET %s: it is a %q, and no file",
			fragglerock.ErrUnexpected,
			vendor,
			said,
			got.Type,
		)
	case got.Encoding != "base64":
		return nil, fmt.Errorf(
			"%w: %s: GET %s: the file's contents come as %q, and not in base64",
			fragglerock.ErrUnexpected, vendor, said, got.Encoding,
		)
	}

	// GitHub breaks the base64 into lines, which the decoder passes over.
	content, err := base64.StdEncoding.DecodeString(got.Content)
	if err != nil {
		return nil, fmt.Errorf("%w: %s: GET %s: the file's contents: %w", fragglerock.ErrUnexpected, vendor, said, err)
	}

	return &File{Path: got.Path, SHA: got.SHA, Content: content}, nil
}

// Directory returns what the directory at the path holds, as it is at the
// ref, the path "" being the root of the tree. GitHub gives a thousand
// entries of one at most. The error of a path that names nothing there
// matches fragglerock.ErrNotFound, and one that names a file is
// fragglerock.ErrUnexpected.
func (r *Reader) Directory(ctx context.Context, owner, repo, path, ref string) ([]Entry, error) {
	var entries []Entry

	segments, query := at(owner, repo, path, ref)

	if _, err := r.reads.Get(ctx, segments, query, &entries); err != nil {
		return nil, err
	}

	return entries, nil
}
