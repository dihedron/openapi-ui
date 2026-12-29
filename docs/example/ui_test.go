package main

import (
	"bytes"
	"os"
	"testing"

	"github.com/dihedron/openapi-ui/page"
)

func TestPageIsUpToDate(t *testing.T) {
	source, err := os.ReadFile("openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	files, err := page.Make("openapi.yaml", source)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range files {
		is, err := ui.ReadFile("ui/" + name)
		if err != nil || !bytes.Equal(is, want) {
			t.Errorf("ui/%s is old: run go generate (%v)", name, err)
		}
	}
}
