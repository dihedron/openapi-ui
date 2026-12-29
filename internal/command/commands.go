// Package command is the command line of openapi-ui.
package command

import (
	"github.com/dihedron/openapi-ui/internal/command/page"
	"github.com/dihedron/openapi-ui/internal/command/version"
)

// Commands is the set of top-level commands.
type Commands struct {
	Page    page.Page       `command:"page" description:"Make or check the page of an API"`
	Version version.Version `command:"version" description:"Show the version and exit"`
}
