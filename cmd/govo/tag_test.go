package main

import (
	"os"
	"testing"
)

func TestApplyTags(t *testing.T) {
	for _, tc := range []struct{ inherited, want string }{
		{"", "-tags=special,other"},
		{" -mod=mod\n", "-mod=mod -tags=special,other"},
		{`-mod=mod "-ldflags=-s -w"`, `-mod=mod "-ldflags=-s -w" -tags=special,other`},
	} {
		t.Setenv("GOFLAGS", tc.inherited)

		if err := applyTags("special,other"); err != nil {
			t.Fatal(err)
		}

		if got := os.Getenv("GOFLAGS"); got != tc.want {
			t.Errorf("GOFLAGS=%q became %q, want %q", tc.inherited, got, tc.want)
		}
	}
}
