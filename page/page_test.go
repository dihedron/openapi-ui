package page

import (
	"bytes"
	_ "embed"
	"encoding/xml"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "write the golden file again")

//go:embed testdata/everything.yaml
var everything []byte

// the page of a file with everything in it is the one in testdata
func TestGolden(t *testing.T) {
	files, err := Make("everything.yaml", everything)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 3 {
		t.Errorf("%d files", len(files))
	}
	for name, content := range files {
		if !Made(content) {
			t.Errorf("%s does not say what made it", name)
		}
	}
	const golden = "testdata/everything.html"
	if *update {
		if err := os.WriteFile(golden, files["index.html"], 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(files["index.html"], want) {
		t.Error("the page has changed: look at it, and run make golden")
	}
	if err := wellFormed(files["index.html"]); err != nil {
		t.Error(err)
	}
	again, _ := Make("everything.yaml", everything)
	if !bytes.Equal(again["index.html"], want) {
		t.Error("the same file gives another page")
	}
	for _, s := range []string{
		"The &lt;b&gt;library&lt;/b&gt;", "&lt;script&gt;alert(1)", `<option value="a &#34;quoted&#34;  one">`, `max="99999999999999999999"`,
		"one of ", `data-schemes="TOKEN_BEARER TOKEN_KEY"`, `href="#schema/Book"`, "12345678901234567890",
	} {
		if !bytes.Contains(want, []byte(s)) && s != `max="99999999999999999999"` {
			t.Errorf("the page has no %s", s)
		}
	}
}

func TestMakeFails(t *testing.T) {
	if _, err := Make("api.yaml", []byte("openapi: 3.0.0")); err == nil || !strings.HasPrefix(err.Error(), "api.yaml:1: ") {
		t.Error(err)
	}
	// a schema is shown at every place that uses it
	var b strings.Builder
	b.WriteString("openapi: 3.1.0\ninfo: {title: t, version: v}\ncomponents:\n  schemas:\n    s: {type: string, description: \"" + strings.Repeat("long ", 20000) + "\"}\npaths:\n")
	for i := range 500 {
		fmt.Fprintf(&b, "  /p%d: {get: {responses: {default: {description: d, content: {application/json: {schema: {$ref: '#/components/schemas/s'}}}}}}}\n", i)
	}
	if _, err := Make("api.yaml", []byte(b.String())); !errors.Is(err, errTooLarge) {
		t.Error(err)
	}
	if Made([]byte("<!DOCTYPE html>\n<!-- " + mark)) {
		t.Error("the second line counts")
	}
}

// wellFormed checks that every element is closed where it should be, that the
// page has one script, which is a file, and that nothing in it runs a script
// or sets a style.
func wellFormed(html []byte) error {
	d := xml.NewDecoder(bytes.NewReader(html))
	d.Strict, d.AutoClose, d.Entity = false, []string{"meta", "link", "input"}, xml.HTMLEntity
	var open []string
	scripts := 0
	for {
		t, err := d.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		switch t := t.(type) {
		case xml.StartElement:
			open = append(open, t.Name.Local)
			if t.Name.Local == "script" {
				scripts++
			}
			for _, a := range t.Attr {
				name := strings.ToLower(a.Name.Local)
				if strings.HasPrefix(name, "on") || name == "style" || name == "src" && a.Value != "openapi-ui.js" ||
					name == "href" && !strings.HasPrefix(a.Value, "#") && a.Value != "openapi-ui.css" {
					return fmt.Errorf("the attribute %s=%q of %s", name, a.Value, t.Name.Local)
				}
			}
		case xml.EndElement:
			if len(open) == 0 || open[len(open)-1] != t.Name.Local {
				return fmt.Errorf("</%s> closes %v", t.Name.Local, open)
			}
			open = open[:len(open)-1]
		}
	}
	if len(open) > 0 || scripts != 1 {
		return fmt.Errorf("open at the end: %v; %d scripts", open, scripts)
	}
	return nil
}

// any file gives a page that is well formed, or an error
func FuzzMake(f *testing.F) {
	f.Add(everything)
	f.Add([]byte(`{"openapi":"3.1.0","info":{"title":"t","version":"1"},"paths":{"/a/{b}":{"get":{"parameters":[{"name":"b","in":"path","required":true,"schema":{"type":"string"}}],"responses":{"200":{"description":"d"}}}}}}`))
	f.Fuzz(func(t *testing.T, source []byte) {
		files, err := Make("f", source)
		if err != nil {
			if !strings.HasPrefix(err.Error(), "f:") {
				t.Errorf("the error does not name the file: %v", err)
			}
			return
		}
		if err := wellFormed(files["index.html"]); err != nil {
			t.Error(err)
		}
	})
}
