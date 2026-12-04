package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
)

type tarEntry struct {
	name string
	body string
}

func makeTarGz(t *testing.T, entries []tarEntry) *bytes.Buffer {
	t.Helper()
	buf := new(bytes.Buffer)
	gz := gzip.NewWriter(buf)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		hdr := &tar.Header{Name: e.name, Mode: 0644, Size: int64(len(e.body)), Typeflag: tar.TypeReg}
		assert.NoError(t, tw.WriteHeader(hdr))
		_, err := tw.Write([]byte(e.body))
		assert.NoError(t, err)
	}
	assert.NoError(t, tw.Close())
	assert.NoError(t, gz.Close())
	return buf
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	assert.NoError(t, err)
	return string(data)
}

func TestExtractTarGzNpm(t *testing.T) {
	dst := t.TempDir()
	tgz := makeTarGz(t, []tarEntry{
		{"package/package.json", `{"name":"a"}`},
		{"package/dist/a.min.js", "a()"},
	})

	assert.NoError(t, extractTarGz(tgz, "npm", dst))
	assert.Equal(t, `{"name":"a"}`, readFile(t, filepath.Join(dst, "package.json")))
	assert.Equal(t, "a()", readFile(t, filepath.Join(dst, "dist", "a.min.js")))
}

func TestExtractTarGzGit(t *testing.T) {
	dst := t.TempDir()
	tgz := makeTarGz(t, []tarEntry{{"owner-repo-abc123/dist/a.min.js", "a()"}})

	assert.NoError(t, extractTarGz(tgz, "git", dst))
	assert.Equal(t, "a()", readFile(t, filepath.Join(dst, "dist", "a.min.js")))
}

func TestExtractTarGzAbsoluteNameStaysInside(t *testing.T) {
	dst := t.TempDir()
	tgz := makeTarGz(t, []tarEntry{{"/abs/a.js", "a()"}})

	assert.NoError(t, extractTarGz(tgz, "npm", dst))
	assert.Equal(t, "a()", readFile(t, filepath.Join(dst, "abs", "a.js")))
}

func TestExtractTarGzRejectsTraversal(t *testing.T) {
	cases := []struct {
		source string
		name   string
	}{
		{"npm", "package/../evil.js"},
		{"npm", "package/../../evil.js"},
		{"npm", "../evil.js"},
		{"npm", "package/dist/../../../evil.js"},
		{"npm", "package/.."},
		{"git", "owner-repo-abc123/../../evil.js"},
		{"git", "owner-repo-abc123/../evil.js"},
	}
	for _, c := range cases {
		t.Run(c.source+" "+c.name, func(t *testing.T) {
			// dst is a child of root so that a one-level escape lands in root, where we can see it.
			root := t.TempDir()
			dst := filepath.Join(root, "work")
			assert.NoError(t, os.Mkdir(dst, 0755))

			tgz := makeTarGz(t, []tarEntry{
				{"package/ok.js", "ok"},
				{c.name, "pwned"},
			})

			err := extractTarGz(tgz, c.source, dst)
			if assert.Error(t, err) {
				assert.Contains(t, err.Error(), "outside the destination directory")
			}

			_, statErr := os.Stat(filepath.Join(root, "evil.js"))
			assert.True(t, os.IsNotExist(statErr), "nothing written next to the destination")
			_, statErr = os.Stat(filepath.Join(filepath.Dir(root), "evil.js"))
			assert.True(t, os.IsNotExist(statErr), "nothing written two levels up")
		})
	}
}

func TestContainedPath(t *testing.T) {
	base := filepath.Join("/tmp", "work")

	inside := map[string]string{
		"a.js":         "a.js",
		"dist/a.js":    "dist/a.js",
		"./a.js":       "a.js",
		"dist/../a.js": "a.js",
		"..a.js":       "..a.js",
		"/a.js":        "a.js",
	}
	for name, want := range inside {
		dst, err := containedPath(base, name)
		assert.NoError(t, err, name)
		assert.Equal(t, filepath.Join(base, want), dst, name)
	}
	for _, name := range []string{"..", "../a.js", "dist/../../a.js", "../work2/a.js"} {
		_, err := containedPath(base, name)
		assert.Error(t, err, name)
	}
}
