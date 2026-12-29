package page

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const api = `{"openapi":"3.1.0","info":{"title":"t","version":"1"},"paths":{"/a":{"get":{"responses":{"200":{"description":"d"}}}}}}`

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestGenerateAndCheck(t *testing.T) {
	dir := t.TempDir()
	o := options{Output: filepath.Join(dir, "a", "ui")}
	o.Args.File = filepath.Join(dir, "api.json")
	generate, check := &Generate{o}, &Check{o}
	if err := generate.Execute(nil); err == nil {
		t.Error("made a page from a file that is not there")
	}
	write(t, o.Args.File, api)
	if err := check.Execute(nil); err == nil {
		t.Error("a page that is not there is up to date")
	}
	for range 2 { // the second time it replaces its own files
		if err := generate.Execute(nil); err != nil {
			t.Fatal(err)
		}
		if err := check.Execute(nil); err != nil {
			t.Error(err)
		}
	}

	// Git on Windows may change the ends of the lines
	index := filepath.Join(o.Output, "index.html")
	content, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	write(t, index, strings.ReplaceAll(string(content), "\n", "\r\n"))
	if err := check.Execute(nil); err != nil {
		t.Error(err)
	}

	write(t, o.Args.File, strings.Replace(api, `"t"`, `"other"`, 1))
	if err := check.Execute(nil); err == nil || !strings.Contains(err.Error(), "index.html is not what") {
		t.Error(err)
	}

	// a file of somebody else stays, and so do the others
	write(t, filepath.Join(o.Output, "openapi-ui.css"), "body {}\n")
	if err := generate.Execute(nil); err == nil || !strings.Contains(err.Error(), "was not made by openapi-ui") {
		t.Error(err)
	}
	if after, _ := os.ReadFile(index); strings.Contains(string(after), "other") {
		t.Error("wrote one file and then stopped")
	}
}
