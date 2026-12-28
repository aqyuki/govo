package main

import (
	"errors"
	"flag"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
)

// errHelpArg reports a "govo help" invocation. go vet's usage refers users to it.
//
//declscope:shared // main.go prints the usage for it
var errHelpArg = errors.New("help requested")

// prepareArgs adapts the command line for the singlechecker driver, which
// owns parsing. It only locates package operands, extracts -tags for package
// loading, and applies govo's CLI policy.
//
//declscope:shared // main.go passes the result to the driver
func prepareArgs(args []string, analyzerFlags *flag.FlagSet) ([]string, string, error) {
	if argsFromVet(args) {
		return args, "", nil
	}

	packages, tags, err := splitArgs(args, analyzerFlags)
	if err != nil {
		return nil, "", err
	}

	if len(packages) == 0 {
		return append(slices.Clip(args), "./..."), tags, nil
	}

	if packages[0] == "help" {
		return nil, "", errHelpArg
	}

	for _, pkg := range packages {
		if strings.HasSuffix(pkg, ".go") {
			return nil, "", errors.New(".go file arguments are not supported; specify a package pattern")
		}
	}

	return args, tags, nil
}

func splitArgs(args []string, analyzerFlags *flag.FlagSet) (packages []string, tags string, err error) {
	for len(args) > 0 {
		arg := args[0]
		if arg == "--" {
			return args[1:], tags, nil
		}

		if !strings.HasPrefix(arg, "-") || arg == "-" {
			break
		}

		args = args[1:]

		name, value, inline := strings.Cut(strings.TrimLeft(arg, "-"), "=")
		if !flagArgTakesValue(name, analyzerFlags) {
			continue
		}

		if !inline {
			if len(args) == 0 {
				return nil, "", fmt.Errorf("flag -%s requires a value", name)
			}

			value, args = args[0], args[1:]
		}

		if name == "tags" {
			tags, err = parseTags(value)
			if err != nil {
				return nil, "", err
			}
		}
	}

	return args, tags, nil
}

// argsFromVet reports whether go vet invoked govo as its vet tool.
func argsFromVet(args []string) bool {
	if len(args) == 0 {
		return false
	}

	last := args[len(args)-1]
	if len(args) == 1 && (last == "-flags" || last == "--flags" || strings.HasPrefix(last, "-V=") || strings.HasPrefix(last, "--V=")) {
		return true
	}
	// go vet passes the absolute path of its generated vet.cfg as the last
	// operand. A user's -config path ending in .cfg is not that protocol.
	return filepath.IsAbs(last) && filepath.Base(last) == "vet.cfg"
}

// flagArgTakesValue reports whether the flag called name takes a value.
func flagArgTakesValue(name string, analyzerFlags *flag.FlagSet) bool {
	if f := analyzerFlags.Lookup(name); f != nil {
		boolFlag, ok := f.Value.(interface{ IsBoolFlag() bool })
		return !ok || !boolFlag.IsBoolFlag()
	}
	// These are value flags of the singlechecker driver. It will still
	// validate their values; the adapter only skips the following operand.
	switch name {
	case "tags", "c", "debug", "cpuprofile", "memprofile", "trace":
		return true
	default:
		return false
	}
}
