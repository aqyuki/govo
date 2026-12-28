// Command govo checks protected Go value object types.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"

	"golang.org/x/tools/go/analysis/singlechecker"

	"github.com/aqyuki/govo"
)

func main() {
	// singlechecker assigns flag.Usage, but flag.Parse reports -help and
	// invalid flags through the command line's own Usage field.
	flag.CommandLine.Usage = func() { printUsage(flag.CommandLine.Output()) }

	args, tags, err := prepareArgs(os.Args[1:], &govo.Analyzer.Flags)
	if errors.Is(err, errHelpArg) {
		printUsage(os.Stdout)
		return
	}

	if err == nil && tags != "" {
		err = applyTags(tags)
	}

	if err != nil {
		fmt.Fprintln(os.Stderr, "govo:", err)
		os.Exit(2)
	}

	os.Args = append(os.Args[:1], args...)

	singlechecker.Main(govo.Analyzer)
}
