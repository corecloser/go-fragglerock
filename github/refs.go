package github

import (
	"context"
	"fmt"
	"strings"

	"go.farcloser.world/fragglerock"
)

// Ref is a git reference, and what it points to.
type Ref struct {
	// Ref is the reference's whole name: "refs/heads/main".
	Ref    string    `json:"ref"`
	Object RefObject `json:"object"`
}

// RefObject is what a reference points to: a "commit", or a "tag" for
// one that is annotated.
type RefObject struct {
	SHA  string `json:"sha"`
	Type string `json:"type"`
}

// Ref returns the reference of that name under refs/: "heads/main" for a
// branch, "tags/v1.0.0" for a tag. The error of a name that is no
// reference matches fragglerock.ErrNotFound, the start of a longer one's
// included.
func (r *Reader) Ref(ctx context.Context, owner, repo, name string) (*Ref, error) {
	return get[Ref](ctx, r.reads, append(within(owner, repo, "git", "ref"), steps(name)...))
}

// Comparison is how a head stands to a base.
type Comparison struct {
	// Status is "ahead", "behind", "identical" or "diverged".
	Status string `json:"status"`
	// AheadBy is how many commits the head has that the base has not, and
	// BehindBy how many the base has that the head has not.
	AheadBy  int `json:"ahead_by"`
	BehindBy int `json:"behind_by"`
}

// Compare returns how head stands to base, each of them a branch, a tag
// or a commit's SHA.
func (r *Reader) Compare(ctx context.Context, owner, repo, base, head string) (*Comparison, error) {
	// Each is held on its own: joined, the end of one and the start of the
	// other are one step of the path, and a name that holds the dots that
	// join them is another comparison.
	if !compared(base) || !compared(head) {
		return nil, fmt.Errorf(
			"%w: %s: a comparison in %s/%s is of a base and a head, and %q or %q is no name of one",
			fragglerock.ErrInvalid, vendor, owner, repo, base, head,
		)
	}

	return get[Comparison](ctx, r.reads, append(within(owner, repo, "compare"), steps(base+"..."+head)...))
}

// compared reports whether a name can be one side of a comparison. It
// holds a name to what git asks of a ref's where the dots that join the
// two sides could be read otherwise: no two dots in a row, no dot at its
// end, and no step that is empty or begins with one.
func compared(name string) bool {
	if strings.Contains(name, "..") || strings.HasSuffix(name, ".") {
		return false
	}

	for step := range strings.SplitSeq(name, "/") {
		if step == "" || strings.HasPrefix(step, ".") {
			return false
		}
	}

	return true
}
