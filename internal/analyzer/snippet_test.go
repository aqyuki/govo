package analyzer_test

import (
	"fmt"
	"slices"
	"strings"

	"pgregory.net/rapid"
)

// snippet is generated code with the diagnostics expected in it.
//
//declscope:shared // the generators of the property tests build snippets
type snippet struct {
	code string
	//declscope:private
	want []snippetFinding
}

// snippetFinding is a diagnostic expected at the byte offset in a snippet.
// marker is the directive that permits the code, or "" if none does.
type snippetFinding struct {
	offset int
	rule   string
	marker string
}

// newSnippet returns the concatenation of parts, each a string or a snippet.
//
//declscope:shared // the generators of the property tests build snippets
func newSnippet(parts ...any) snippet {
	var joined snippet

	for _, part := range parts {
		switch part := part.(type) {
		case string:
			joined.code += part
		case snippet:
			for _, finding := range part.want {
				finding.offset += len(joined.code)
				joined.want = append(joined.want, finding)
			}

			joined.code += part.code
		default:
			panic(fmt.Sprintf("unexpected part %T", part))
		}
	}

	return joined
}

// reported returns s with a diagnostic at its start.
//
//declscope:shared // the generators of the property tests build snippets
func (s snippet) reported(rule, marker string) snippet {
	s.want = append(slices.Clone(s.want), snippetFinding{rule: rule, marker: marker})
	return s
}

// snippetIndex draws an index below n. Unlike those of rapid.IntRange and
// rapid.SampledFrom, which favor small values, all are equally likely, so the
// last of many alternatives is tried as often as the first.
//
//declscope:shared // the generators of the property tests choose with it
func snippetIndex(t *rapid.T, label string, n int) int {
	return rapid.Custom(func(t *rapid.T) int {
		index := 0

		for _, bit := range rapid.SliceOfN(rapid.Bool(), 12, 12).Draw(t, "bits") {
			index *= 2
			if bit {
				index++
			}
		}

		return index % n
	}).Draw(t, label)
}

// snippetChoice draws one of choices, all of which are equally likely.
//
//declscope:shared // the generators of the property tests choose with it
func snippetChoice[T any](t *rapid.T, label string, choices []T) T {
	return choices[snippetIndex(t, label, len(choices))]
}

// snippetHole is where a value goes in the statements of snippetPositions,
// and snippetType is the type that the value is converted to.
const (
	snippetHole = "□"
	snippetType = "TYPE"
)

// snippetPositions are statements that convert a value to a type implicitly.
//
//declscope:shared // the property tests of values place them at each position
var snippetPositions = []string{
	"var _ TYPE = □",
	"var _, _ TYPE = □, □",
	"var v TYPE; v = □; _ = v",
	"*new(TYPE) = □",
	"func(TYPE) {}(□)",
	"func(int, ...TYPE) {}(0, □, □)",
	"type named func(TYPE); named(nil)(□)",
	"type alias = func(int, ...TYPE); alias(nil)(0, □, □)",
	"go func(TYPE) {}(□)",
	"defer func(TYPE) {}(□)",
	"func() TYPE { return □ }()",
	"func() (_ TYPE, _ error) { return □, nil }()",
	"_ = []TYPE{□, □}",
	"_ = [...]TYPE{2: □}",
	"_ = [][]TYPE{{□}}",
	"_ = map[string]TYPE{\"\": □}",
	"_ = struct{ v TYPE }{□}",
	"_ = struct{ v TYPE }{v: □}",
	"_ = &struct{ v TYPE }{v: □}",
	"make([]TYPE, 1)[0] = □",
	"make(map[string]TYPE)[\"\"] = □",
	"_ = append([]TYPE(nil), □, □)",
	"make(chan TYPE, 1) <- □",
	"select { case make(chan TYPE) <- □: default: }",
	"if v := TYPE(*new(TYPE)); true { v = □; _ = v }",
	"_ = func() any { return func(TYPE) any { return nil }(□) }",
}

// snippetKeyPositions are the positions that need a comparable type.
//
//declscope:shared // the property tests of values place them at each position
var snippetKeyPositions = []string{
	"_ = map[TYPE]string{□: \"\"}",
	"_ = make(map[TYPE]string)[□]",
	"_, _ = make(map[TYPE]string)[□]",
	"make(map[TYPE]string)[□] = \"\"",
	"delete(make(map[TYPE]string), □)",
}

// fillSnippet returns position, a statement that converts each value it holds
// to the type name, with the values that value draws.
//
//declscope:shared // the property tests of values place them at each position
func fillSnippet(position, name string, value func() snippet) snippet {
	parts := []any{}

	for i, code := range strings.Split(strings.ReplaceAll(position, snippetType, name), snippetHole) {
		if i > 0 {
			parts = append(parts, value())
		}

		parts = append(parts, code)
	}

	return newSnippet(parts...)
}

// checkSnippet analyzes a file that consists of code and declarations, and
// compares its diagnostics with those expected in code. granted lists the
// markers of the function in code.
//
//declscope:shared // the property tests check the code they generate with it
func checkSnippet(t *rapid.T, h *harness, code snippet, declarations string, granted []string) {
	t.Helper()

	var want []string

	for _, finding := range code.want {
		if finding.marker != "" && slices.Contains(granted, finding.marker) {
			continue
		}

		before := code.code[:finding.offset]
		line := strings.Count(before, "\n") + 1
		column := finding.offset - strings.LastIndex(before, "\n")
		want = append(want, fmt.Sprintf("%d:%d: %s", line, column, finding.rule))
	}

	source := code.code + declarations

	var got []string
	for _, d := range h.analyze(t, "example.com/test/p", map[string]string{"p.go": source}) {
		got = append(got, fmt.Sprintf("%d:%d: %s", d.line, d.column, d.rule))
	}

	slices.Sort(want)
	slices.Sort(got)

	if !slices.Equal(got, want) {
		t.Fatalf("got diagnostics %q, want %q in\n%s", got, want, source)
	}
}
