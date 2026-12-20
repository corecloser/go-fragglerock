package github_test

import (
	"bytes"
	"encoding/base64"
	"errors"
	"net/http"
	"strings"
	"testing"

	"go.farcloser.world/fragglerock"
)

// lines is content in base64 the way GitHub gives it: in lines of sixty
// characters, the last one ended too.
func lines(content []byte) string {
	encoded := base64.StdEncoding.EncodeToString(content)

	var broken strings.Builder

	for len(encoded) > 60 {
		broken.WriteString(encoded[:60] + `\n`)
		encoded = encoded[60:]
	}

	return broken.String() + encoded + `\n`
}

// A file is its bytes, whatever they are, read at the ref asked for, and
// at none when none is.
func TestAFileIsItsBytes(t *testing.T) {
	t.Parallel()

	every := make([]byte, 0, 1024)
	for index := range 1024 {
		every = append(every, byte(index))
	}

	for name, content := range map[string][]byte{
		"text":       []byte("name: ci\non: [push]\n"),
		"empty":      {},
		"one byte":   {0},
		"every byte": every,
	} {
		for _, ref := range []string{"", "v1.2.3", "refs/heads/release/1.0"} {
			path := "/repos/octo/hello/contents/.github/workflows/ci.yml"

			reader, came := answering(t, map[string]answer{path: {body: `{
				"type": "file", "encoding": "base64", "size": 625, "name": "ci.yml",
				"path": ".github/workflows/ci.yml", "sha": "3d21ec53a331a6f037a91c368710b99387d012c1",
				"content": "` + lines(content) + `",
				"download_url": "https://raw.githubusercontent.com/octo/hello/main/.github/workflows/ci.yml"
			}`}})

			file, err := reader.File(t.Context(), "octo", "hello", ".github/workflows/ci.yml", ref)
			if err != nil {
				t.Fatalf("%s at %q: %v", name, ref, err)
			}

			if !bytes.Equal(file.Content, content) || file.Path != ".github/workflows/ci.yml" ||
				file.SHA != "3d21ec53a331a6f037a91c368710b99387d012c1" {
				t.Errorf("%s at %q: read %+v", name, ref, file)
			}

			want := ""
			if ref != "" {
				want = "ref=" + strings.ReplaceAll(ref, "/", "%2F")
			}

			if asked := came(); len(asked) != 1 || asked[0].path != path || asked[0].query != want {
				t.Errorf("%s at %q: asked %+v, want %s ?%s", name, ref, asked, path, want)
			}
		}
	}
}

// What is at the path and is no file GitHub gives this way is an error
// that says so, and never a file of other bytes.
func TestWhatIsNoFile(t *testing.T) {
	t.Parallel()

	for name, test := range map[string]struct {
		status int
		body   string
		want   error
	}{
		"nothing there": {http.StatusNotFound, `{"message":"Not Found"}`, fragglerock.ErrNotFound},
		"a directory":   {0, `[{"type":"file","name":"ci.yml","path":"x/ci.yml"}]`, fragglerock.ErrUnexpected},
		"a submodule": {
			0, `{"type":"submodule","name":"x","path":"x","sha":"3d21","submodule_git_url":"git://example.org/x.git"}`,
			fragglerock.ErrUnexpected,
		},
		"a link out of the tree": {
			0, `{"type":"symlink","name":"x","path":"x","sha":"3d21","target":"/etc/passwd"}`, fragglerock.ErrUnexpected,
		},
		"what says base64 and is no file": {
			0, `{"type":"symlink","encoding":"base64","name":"x","path":"x","sha":"3d21","content":"aGVsbG8="}`,
			fragglerock.ErrUnexpected,
		},
		"a file of more than 1 MB": {
			0, `{"type":"file","encoding":"none","size":1048577,"name":"x","path":"x","sha":"3d21","content":""}`,
			fragglerock.ErrUnexpected,
		},
		"a file with no encoding said": {
			0, `{"type":"file","name":"x","path":"x","sha":"3d21","content":"aGVsbG8="}`, fragglerock.ErrUnexpected,
		},
		"what is no base64": {
			0, `{"type":"file","encoding":"base64","name":"x","path":"x","sha":"3d21","content":"aGVsbG8"}`,
			fragglerock.ErrUnexpected,
		},
		"no type said": {0, `{"encoding":"base64","content":"aGVsbG8="}`, fragglerock.ErrUnexpected},
	} {
		reader, _ := answering(t, map[string]answer{
			"/repos/octo/hello/contents/x": {status: test.status, body: test.body},
		})

		file, err := reader.File(t.Context(), "octo", "hello", "x", "")
		if !errors.Is(err, test.want) || file != nil {
			t.Errorf("%s: file %+v, err %v; want none, and %v", name, file, err, test.want)
		}
	}
}

// A directory asked of a path that names a file is an error, and not an
// empty directory.
func TestADirectoryThatIsAFile(t *testing.T) {
	t.Parallel()

	reader, _ := answering(t, map[string]answer{
		"/repos/octo/hello/contents/go.mod": {
			body: `{"type":"file","encoding":"base64","name":"go.mod","path":"go.mod","content":""}`,
		},
	})

	entries, err := reader.Directory(t.Context(), "octo", "hello", "go.mod", "")
	if !errors.Is(err, fragglerock.ErrUnexpected) || entries != nil {
		t.Errorf("entries %+v, err %v; want none, and ErrUnexpected", entries, err)
	}

	if _, err := reader.Directory(t.Context(), "octo", "hello", "docs", ""); !errors.Is(err, fragglerock.ErrNotFound) {
		t.Errorf("a path that names nothing: %v, want ErrNotFound", err)
	}
}
