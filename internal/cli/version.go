package cli

import (
	"flag"
	"fmt"
	"io"

	"github.com/aac/ask/internal/version"
)

// BinaryVersion is the build-time version, mirrored from internal/version
// for backwards compatibility with anything reading it from this package.
// The canonical injection target is internal/version.Binary.
var BinaryVersion = version.Binary

func runVersion(args []string) int {
	fs := flag.NewFlagSet("version", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.Usage = noUsage
	if err := fs.Parse(args); err != nil {
		return handleParseErr(err, fs, "version", "ask version", "Print the binary's version.")
	}
	if refuseExtraArgs(fs, args, 0) {
		return 2
	}
	fmt.Println(version.String())
	return 0
}
