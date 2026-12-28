package main

import (
	"errors"
	"fmt"
	"os"
	"strings"
)

//declscope:shared // arg.go extracts -tags with it
func parseTags(value string) (string, error) {
	tags := strings.Join(strings.FieldsFunc(value, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\t'
	}), ",")
	if tags == "" || strings.HasPrefix(tags, "-") {
		return "", errors.New("-tags requires at least one build tag")
	}

	return tags, nil
}

// applyTags makes package loading select files with tags. singlechecker
// accepts -tags but does not apply it to go/packages, which invokes go list,
// which reads GOFLAGS.
//
//declscope:shared // main.go applies -tags before the driver loads packages
func applyTags(tags string) error {
	goFlags := strings.TrimSpace(os.Getenv("GOFLAGS"))
	if goFlags != "" {
		goFlags += " "
	}

	if err := os.Setenv("GOFLAGS", goFlags+"-tags="+tags); err != nil {
		return fmt.Errorf("set GOFLAGS: %w", err)
	}

	return nil
}
