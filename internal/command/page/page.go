// Package page holds the commands that make the page of an API and check it.
package page

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/dihedron/openapi-ui/page"
)

// Page is the object of the commands.
type Page struct {
	Generate Generate `command:"generate" description:"Write the page of an OpenAPI file"`
	Check    Check    `command:"check" description:"Fail if the page is not the one that generate would write"`
}

// options are what both commands take.
type options struct {
	Output string `short:"o" long:"output" value-name:"DIR" default:"openapi-ui" description:"The directory of the page"`
	Args   struct {
		File string `positional-arg-name:"FILE" description:"The OpenAPI 3.1 file, in YAML or JSON"`
	} `positional-args:"yes" required:"yes"`
}

// Generate writes the three files of the page.
type Generate struct {
	options
}

// Execute runs the command. It replaces only files that openapi-ui made, and
// looks at all of them before it writes the first.
func (cmd *Generate) Execute([]string) error {
	files, err := cmd.make()
	if err != nil {
		return err
	}
	for name := range files {
		path := filepath.Join(cmd.Output, name)
		old, err := os.ReadFile(path) //nolint:gosec // the user names the directory
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return fmt.Errorf("the page: %w", err)
		}
		if !page.Made(old) {
			return fmt.Errorf("%s was not made by openapi-ui: move it, or choose another directory with --output", path)
		}
	}
	if err := os.MkdirAll(cmd.Output, 0o755); err != nil { //nolint:gosec // source files, for everybody
		return fmt.Errorf("the page: %w", err)
	}
	for _, name := range slices.Sorted(maps.Keys(files)) {
		if err := os.WriteFile(filepath.Join(cmd.Output, name), files[name], 0o644); err != nil { //nolint:gosec // source files, for everybody
			return fmt.Errorf("the page: %w", err)
		}
	}
	return nil
}

// Check compares the page with the one that Generate would write.
type Check struct {
	options
}

// Execute runs the command. Git may have given the files the line ends of
// Windows: that is no difference.
func (cmd *Check) Execute([]string) error {
	files, err := cmd.make()
	if err != nil {
		return err
	}
	for _, name := range slices.Sorted(maps.Keys(files)) {
		path := filepath.Join(cmd.Output, name)
		is, err := os.ReadFile(path) //nolint:gosec // the user names the directory
		if err != nil {
			return fmt.Errorf("the page: %w", err)
		}
		if !bytes.Equal(bytes.ReplaceAll(is, []byte("\r\n"), []byte("\n")), files[name]) {
			return fmt.Errorf("%s is not what openapi-ui makes from %s: run \"openapi-ui page generate\" again", path, cmd.Args.File)
		}
	}
	return nil
}

// make reads the OpenAPI file and gives the files of its page.
func (o *options) make() (map[string][]byte, error) {
	source, err := os.ReadFile(o.Args.File)
	if err != nil {
		return nil, fmt.Errorf("the OpenAPI file: %w", err)
	}
	return page.Make(filepath.ToSlash(o.Args.File), source)
}
