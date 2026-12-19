package analyzer_test

import (
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The tests in this file render the cases that the Quint model in spec
// exports as Go code, and check that govo reports what the model expects.

// modelFinding is a diagnostic that the model expects in a line. about is the
// type or rule ID that a diagnostic about a directive concerns.
type modelFinding struct {
	file  string
	line  int
	rule  string
	about string
}

// modelPackage collects generated files and what is expected in them.
type modelPackage struct {
	files map[string]string
	want  []modelFinding
}

func newModelPackage() *modelPackage {
	return &modelPackage{files: make(map[string]string)}
}

// add appends code to file, and returns the number of its first line.
func (p *modelPackage) add(file, code string) int {
	if p.files[file] == "" {
		p.files[file] = "package p\n"
	}

	line := strings.Count(p.files[file], "\n") + 1
	p.files[file] += code + "\n"

	return line
}

func (p *modelPackage) expect(file string, line int, rule, about string) {
	if rule != "" {
		p.want = append(p.want, modelFinding{file, line, rule, about})
	}
}

// check compares the diagnostics of p with those expected. about extracts
// what a diagnostic concerns from its message.
func (p *modelPackage) check(t *testing.T, about *regexp.Regexp) {
	t.Helper()

	var got []modelFinding

	for _, d := range newHarness().analyze(t, "example.com/test/p", p.files) {
		finding := modelFinding{file: d.file, line: d.line, rule: d.rule}
		if about != nil {
			if match := about.FindStringSubmatch(d.message); match != nil {
				finding.about = match[1]
			}
		}

		got = append(got, finding)
	}

	modelDifference(t, "unexpected", p.files, got, p.want)
	modelDifference(t, "missing", p.files, p.want, got)
}

// modelDifference reports the findings in a that are not in b, counting
// repetitions.
func modelDifference(t *testing.T, kind string, files map[string]string, a, b []modelFinding) {
	t.Helper()

	counts := make(map[modelFinding]int)
	for _, finding := range b {
		counts[finding]++
	}

	reported := 0

	for _, finding := range a {
		if counts[finding]--; counts[finding] >= 0 {
			continue
		}

		if reported++; reported > 10 {
			t.Errorf("more %s diagnostics are omitted", kind)
			return
		}

		lines := strings.Split(files[finding.file], "\n")
		context := lines[max(finding.line-6, 0):min(finding.line+6, len(lines))]
		t.Errorf("%s %s about %q at %s:%d, around\n%s", kind, finding.rule, finding.about, finding.file, finding.line, strings.Join(context, "\n"))
	}
}

func readModelCases[T any](t *testing.T, name string) []T {
	t.Helper()

	data, err := os.ReadFile(filepath.Join("testdata", "model", name))
	if err != nil {
		t.Fatal(err)
	}

	var cases []T
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}

	if len(cases) == 0 {
		t.Fatalf("%s has no cases", name)
	}

	return cases
}

type modelContext struct {
	Declaring bool
	Decl      string
	Granted   map[string][]string
}

type modelUse struct {
	Tag   string
	Value json.RawMessage
}

type modelConversionCase struct {
	Context modelContext
	Want    []struct {
		Use  modelUse
		Rule string
	}
}

// modelMarkers returns the directives that grant permissions.
func modelMarkers(granted map[string][]string) string {
	var directives strings.Builder

	for _, name := range []string{"T", "U"} {
		command := map[string]string{
			"construct": "factory", "extract": "converter", "construct extract": "op",
		}[strings.Join(slices.DeleteFunc(slices.Clone(granted[name]), func(p string) bool { return p == "scale" }), " ")]
		if command != "" {
			fmt.Fprintf(&directives, "//govo:%s %s\n", command, name)
		}

		if slices.Contains(granted[name], "scale") {
			fmt.Fprintf(&directives, "//govo:scalar %s\n", name)
		}
	}

	return directives.String()
}

// modelFamily is a kind of underlying type for the protected types T and U.
type modelFamily struct {
	name         string
	declarations string
	// raw is the unprotected type with the same underlying type.
	raw string
	// variables and constants are operands by the type that the model names.
	variables map[string]string
	constants map[string]string
	// tags are the uses that the underlying type permits.
	tags []string
}

var modelFamilies = []modelFamily{
	{
		name: "number",
		declarations: `
//govo:protect
type T int

//govo:protect
type U int

const (
	constT T = 1
	constU U = 1
	constRaw int = 1
)

var (
	t T
	u U
	raw int
	shift uint
)
`,
		raw:       "int",
		variables: map[string]string{"T": "t", "U": "u", "raw": "raw", "untyped": "1"},
		constants: map[string]string{"T": "constT", "U": "constU", "raw": "constRaw", "untyped": "1"},
		tags:      []string{"Convert", "Alias", "Implicit", "Operate"},
	},
	{
		name: "slice",
		declarations: `
//govo:protect
type T []int

//govo:protect
type U []int

var (
	t T
	u U
	raw []int
)
`,
		raw:       "[]int",
		variables: map[string]string{"T": "t", "U": "u", "raw": "raw"},
		tags:      []string{"Convert", "Alias", "Assign"},
	},
}

// declare returns a declaration of a value of each of the forms that use has
// in this family, or none if the underlying type does not permit it.
func (f modelFamily) declare(t *testing.T, use modelUse, constant bool) []string {
	t.Helper()

	operands := f.variables
	if constant {
		operands = f.constants
	}

	if operands == nil || !slices.Contains(f.tags, use.Tag) {
		return nil
	}

	typeName := func(name string) string {
		return cmp.Or(map[string]string{"raw": f.raw, "interface": "any"}[name], name)
	}

	var value struct{ Source, Target, How, Operand string }

	if use.Tag == "Implicit" {
		use.Value = json.RawMessage(`{"Operand":` + string(use.Value) + `}`)
	}

	if err := json.Unmarshal(use.Value, &value); err != nil {
		t.Fatal(err)
	}

	switch use.Tag {
	case "Convert":
		operand, ok := operands[value.Source]
		if !ok {
			return nil
		}

		return []string{fmt.Sprintf("_ = (%s)(%s)", typeName(value.Target), operand)}
	case "Alias":
		return []string{fmt.Sprintf("_ = (*%s)(&%s)", typeName(value.Target), operands[value.Source])}
	case "Assign":
		return []string{fmt.Sprintf("_ %s = %s", typeName(value.Target), operands[value.Source])}
	case "Implicit":
		if value.Operand == "constant" {
			return []string{"_ T = 1", "_ T = -(2 + 3)"}
		}

		return []string{"_ T = 1 << shift"}
	}

	untyped := "3"
	if value.Operand == "expression" {
		untyped = "(1 << shift)"
	}

	// Comparing the result keeps the declared value from being a T, which is
	// itself reported for constants outside the declaration file.
	forms := []string{"_ = %[1]s*%[2]s == %[1]s", "_ = %[2]s*%[1]s == %[1]s", "_ = %[1]s/%[2]s == %[1]s"}
	if value.How == "value" {
		forms = []string{"_ = %[1]s+%[2]s == %[1]s", "_ = %[2]s/%[1]s == %[1]s", "_ = %[1]s%%%[2]s == %[1]s", "_ = %[1]s < %[2]s"}
	}

	for i, form := range forms {
		forms[i] = fmt.Sprintf(form, operands["T"], untyped)
	}

	return forms
}

func TestModelConversions(t *testing.T) {
	cases := readModelCases[modelConversionCase](t, "conversions.json")

	for _, family := range modelFamilies {
		t.Run(family.name, func(t *testing.T) {
			p := newModelPackage()
			p.add("declaring.go", family.declarations)

			for i, c := range cases {
				if family.name == "slice" && slices.Contains(c.Context.Granted["T"], "scale") {
					continue
				}

				file := "declaring.go"
				if !c.Context.Declaring {
					file = "other.go"
				}

				keyword := "var "

				switch c.Context.Decl {
				case "func":
					p.add(file, fmt.Sprintf("%sfunc f%d(T, U) (_ T, _ U) {", modelMarkers(c.Context.Granted), i))
				case "const":
					keyword = "const "
				}

				for _, want := range c.Want {
					for _, declaration := range family.declare(t, want.Use, c.Context.Decl == "const") {
						line := p.add(file, keyword+declaration)
						p.expect(file, line, want.Rule, "")
					}
				}

				if c.Context.Decl == "func" {
					p.add(file, "return\n}\n")
				}
			}

			p.check(t, nil)
		})
	}
}

type modelMarkerCase struct {
	Fn struct {
		Declared []string
		Accepts  []string
		Returns  []string
	}
	Doc []struct {
		Command string
		Types   []string
	}
	Findings []struct {
		Line  int
		Rule  string
		About string
	}
	Granted map[string][]string
}

// modelProbes are the uses that need each permission for each type, where t
// and u have the types T and U.
var modelProbes = []struct{ name, permission, code, rule string }{
	{"T", "construct", "_ = T(1)", "GOV001"},
	{"T", "extract", "_ = int(t)", "GOV002"},
	{"T", "scale", "_ = t * 2", "GOV003"},
	{"U", "construct", `_ = U("")`, "GOV001"},
	{"U", "extract", "_ = string(u)", "GOV002"},
}

func TestModelMarkers(t *testing.T) {
	declarations := map[string]string{
		"T": "//govo:protect\ntype T int\n\nvar t T\n",
		"U": "//govo:protect\ntype U string\n\nvar u U\n",
	}

	packages := make(map[string]*modelPackage)

	for i, c := range readModelCases[modelMarkerCase](t, "markers.json") {
		declared := strings.Join(c.Fn.Declared, "")

		p := packages[declared]
		if p == nil {
			p = newModelPackage()
			packages[declared] = p

			for name, declaration := range declarations {
				if slices.Contains(c.Fn.Declared, name) {
					p.add("declaring.go", declaration)
				} else {
					p.add("other.go", declaration)
				}
			}
		}

		for line, directive := range c.Doc {
			number := p.add("declaring.go", strings.TrimSpace("//govo:"+directive.Command+" "+strings.Join(directive.Types, " ")))

			var findings []modelFinding

			for _, finding := range c.Findings {
				if finding.Line == line {
					findings = append(findings, modelFinding{"declaring.go", number, finding.Rule, finding.About})
				}
			}

			for _, finding := range findings {
				p.expect(finding.file, finding.line, finding.rule, finding.about)
			}

			// The model has sets of findings, while govo reports each mention of an
			// invalid type.
			if len(directive.Types) == 2 && directive.Types[0] == directive.Types[1] {
				for _, finding := range findings {
					if finding.rule == "GOVD001" {
						p.expect(finding.file, finding.line, finding.rule, finding.about)
					}
				}
			}
		}

		// A type is accepted as a parameter, through a pointer, or as the
		// receiver.
		receiver, params := "", slices.Clone(c.Fn.Accepts)
		if slices.Contains(params, "T") {
			switch i % 3 {
			case 1:
				params[0] = "*T"
			case 2:
				receiver, params = "(T) ", params[1:]
			}
		}

		results := ""
		for _, name := range c.Fn.Returns {
			results += "_ " + name + ", "
		}

		p.add("declaring.go", fmt.Sprintf("func %sf%d(%s) (%s) {", receiver, i, strings.Join(params, ", "), results))

		for _, probe := range modelProbes {
			if !slices.Contains(c.Fn.Declared, probe.name) {
				continue
			}

			line := p.add("declaring.go", probe.code)
			if !slices.Contains(c.Granted[probe.name], probe.permission) {
				p.expect("declaring.go", line, probe.rule, "")
			}
		}

		p.add("declaring.go", "return\n}\n")
	}

	for declared, p := range packages {
		t.Run(declared, func(t *testing.T) {
			p.check(t, regexp.MustCompile(`^GOVD.*\b([TU])\b`))
		})
	}
}

type modelIgnoreDirective struct {
	Rules  []string
	Reason bool
}

func (d modelIgnoreDirective) String() string {
	text := strings.TrimSpace("//govo:ignore " + strings.Join(d.Rules, ","))
	if d.Reason {
		text += " // reason"
	}

	return text
}

type modelIgnoreCase struct {
	Above    []modelIgnoreDirective
	Trailing []modelIgnoreDirective
	Found    []string
	Strict   bool
	Want     []struct {
		Pos   int
		Rule  string
		About string
	}
}

func TestModelIgnores(t *testing.T) {
	packages := map[bool]*modelPackage{false: newModelPackage(), true: newModelPackage()}
	for _, p := range packages {
		p.add("p.go", "//govo:protect\ntype T int\n\nvar (\n\tt T\n\traw int\n)\n")
	}

	for i, c := range readModelCases[modelIgnoreCase](t, "ignores.json") {
		p := packages[c.Strict]

		// lines holds the line of each position in the model.
		var lines []int
		for _, directive := range c.Above {
			lines = append(lines, p.add("p.go", directive.String()))
		}

		directive, function := "", ""

		var expressions []string

		for _, rule := range c.Found {
			switch rule {
			case "GOV001":
				expressions = append(expressions, "T(raw)")
			case "GOV002":
				expressions = append(expressions, "int(t)")
			case "GOVD001":
				directive = "//govo:unknown"
			case "GOVD004":
				p.add("p.go", "//govo:factory")

				directive = "//govo:factory"
				function = fmt.Sprintf("func f%d() T { return t }", i)
			}
		}

		statement := cmp.Or(function, "var _ = []any{"+strings.Join(expressions, ", ")+"}")

		lines = append(lines, p.add("p.go", cmp.Or(directive, "// No other directive.")))

		for _, trailing := range c.Trailing {
			statement += " " + trailing.String()
		}

		line := p.add("p.go", statement+"\n")
		lines = append(lines, line, line)

		for _, want := range c.Want {
			p.expect("p.go", lines[want.Pos], want.Rule, want.About)
		}
	}

	// The model tells apart the rule IDs that diagnostics about ignore
	// directives concern.
	about := regexp.MustCompile(`ignore rule "?(\w+)`)

	t.Run("reasons optional", func(t *testing.T) {
		packages[false].check(t, about)
	})
	t.Run("reasons required", func(t *testing.T) {
		harnessRequireReasons(t)
		packages[true].check(t, about)
	})
}
