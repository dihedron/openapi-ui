// Command openapi-ui makes a page to read and try an HTTP API from its OpenAPI
// file.
package main

import (
	"errors"
	"fmt"
	"os"

	"github.com/dihedron/openapi-ui/internal/command"
	"github.com/jessevdk/go-flags"
)

// Exit statuses of the command line.
const (
	exitOK     = 0
	exitFailed = 1
	exitUsage  = 3
)

func main() {
	os.Exit(run())
}

// run parses the command line and runs the command; it returns the exit
// status, for main to exit with.
func run() int {
	options := command.Commands{}
	_, err := flags.NewParser(&options, flags.HelpFlag|flags.PassDoubleDash).Parse()
	if err == nil {
		return exitOK
	}
	var flagsErr *flags.Error
	if errors.As(err, &flagsErr) {
		if flagsErr.Type == flags.ErrHelp {
			_, _ = fmt.Fprintln(os.Stdout, flagsErr.Message)
			return exitOK
		}
		_, _ = fmt.Fprintln(os.Stderr, err)
		return exitUsage
	}
	_, _ = fmt.Fprintln(os.Stderr, "openapi-ui:", err)
	return exitFailed
}
