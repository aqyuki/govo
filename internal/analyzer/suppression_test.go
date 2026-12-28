package analyzer_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

// suppressionSimpleStatements are the kinds of statements without nested
// statements of other kinds.
var suppressionSimpleStatements = []string{
	"expression", "declaration", "call", "one-line if", "declaration group",
}

var suppressionStatements = slices.Concat(suppressionSimpleStatements, []string{
	"if", "else", "for", "range", "block", "switch", "select", "label",
	"deferred function literal", "function literal argument",
})

// suppressionProgram is a generated function with diagnostics at known lines
// and the places where an ignore directive can be written.
type suppressionProgram struct {
	t     *rapid.T
	lines []string
	// violations are in source order.
	violations []suppressionViolation
	targets    []suppressionTarget
	// gaps are the lines before which a standalone directive has no target.
	gaps []int
	// labels counts the labels, whose names must be unique.
	labels int
}

type suppressionViolation struct {
	line int
	rule string
}

// suppressionTarget is a statement, declaration, or clause that starts at
// line. covered holds the indexes of the violations in it but outside its
// nested statements.
type suppressionTarget struct {
	line    int
	covered []int
}

// violation returns an expression with a diagnostic in the line that is
// written next, and records its index in covered.
func (p *suppressionProgram) violation(covered *[]int) string {
	*covered = append(*covered, len(p.violations))

	violation := suppressionViolation{line: len(p.lines), rule: "GOV001"}
	code := "T(raw)"

	if rapid.Bool().Draw(p.t, "extraction") {
		violation.rule, code = "GOV002", "int(t)"
	}

	p.violations = append(p.violations, violation)

	return code
}

func (p *suppressionProgram) write(format string, args ...any) {
	p.lines = append(p.lines, fmt.Sprintf(format, args...))
}

// block writes the statements of a block and the line that closes it.
func (p *suppressionProgram) block(depth int, closing string) {
	p.statements(depth)
	p.gaps = append(p.gaps, len(p.lines))
	p.write("%s", closing)
}

func (p *suppressionProgram) statements(depth int) {
	for range snippetIndex(p.t, "statements", 3) {
		kinds := suppressionStatements
		if depth == 0 {
			kinds = suppressionSimpleStatements
		}

		p.statement(snippetChoice(p.t, "statement", kinds), depth)
	}
}

// target records what write writes as a target. write receives where to
// record the violations that a directive before the target covers.
func (p *suppressionProgram) target(write func(covered *[]int)) {
	target := suppressionTarget{line: len(p.lines)}
	write(&target.covered)
	p.targets = append(p.targets, target)
}

// clause writes a clause of a switch or select statement, which ends where
// the next clause or the statement ends.
func (p *suppressionProgram) clause(depth int, format string) {
	p.target(func(covered *[]int) {
		p.write(format, p.violation(covered))
		p.statements(depth)
	})
}

// statement writes a statement of kind, one of suppressionStatements.
func (p *suppressionProgram) statement(kind string, depth int) {
	p.target(func(covered *[]int) {
		switch kind {
		case "expression":
			p.write("_ = %s", p.violation(covered))
		case "declaration":
			p.write("var _ = %s", p.violation(covered))
		case "call":
			p.write("use(")

			for range 2 {
				p.gaps = append(p.gaps, len(p.lines))
				p.write("%s,", p.violation(covered))
			}

			p.write(")")
		case "one-line if":
			// The violation in the body is not in the header.
			var body []int

			header := p.violation(covered)
			p.write("if use(%s) { _ = %s }", header, p.violation(&body))
		case "declaration group":
			p.write("var (")

			for range 2 {
				p.target(func(spec *[]int) {
					p.write("_ = %s", p.violation(spec))

					*covered = append(*covered, *spec...)
				})
			}

			p.gaps = append(p.gaps, len(p.lines))
			p.write(")")
		case "if":
			p.write("if use(%s) {", p.violation(covered))
			p.block(depth-1, "}")
		case "else":
			p.write("if use(%s) {", p.violation(covered))
			p.block(depth-1, "} else {")
			p.block(depth-1, "}")
		case "for":
			p.write("for use(%s) {", p.violation(covered))
			p.block(depth-1, "}")
		case "range":
			p.write("for range count(%s) {", p.violation(covered))
			p.block(depth-1, "}")
		case "block":
			p.write("{")
			p.block(depth-1, "}")
		case "switch":
			p.write("switch use(%s) {", p.violation(covered))
			p.clause(depth-1, "case use(%s):")
			p.target(func(*[]int) {
				p.write("default:")
				p.statements(depth - 1)
			})
			p.gaps = append(p.gaps, len(p.lines))
			p.write("}")
		case "select":
			p.write("select {")
			p.clause(depth-1, "case values <- %s:")
			p.clause(depth-1, "case <-receive(%s):")
			p.gaps = append(p.gaps, len(p.lines))
			p.write("}")
		case "label":
			p.labels++
			label := fmt.Sprintf("L%d", p.labels)
			p.write("%s:", label)
			p.write("for use(%s) {", p.violation(covered))
			p.write("if t == t { break %s }", label)
			p.block(depth-1, "}")
		case "deferred function literal":
			p.write("defer func() {")
			p.block(depth-1, "}()")
		case "function literal argument":
			// The arguments around a function literal are in the statement, but
			// its body is not.
			p.write("use(%s, func() {", p.violation(covered))
			p.statements(depth - 1)
			p.gaps = append(p.gaps, len(p.lines))
			p.write("}, %s)", p.violation(covered))
		}
	})
}

// suppressionDirective is an ignore directive written in a program.
type suppressionDirective struct {
	// line is the line of the directive, or the line it precedes.
	line     int
	trailing bool
	// covered holds the indexes of the violations that it applies to.
	covered []int
	// misplaced is set if the directive has no target.
	misplaced bool
}

// directive draws where an ignore directive is written. The target at the
// line first is as likely as all the other places together.
func (p *suppressionProgram) directive(first int) suppressionDirective {
	targets := p.targets

	switch snippetIndex(p.t, "place", 6) {
	case 0:
		// Trailing directives apply to their whole line.
		d := suppressionDirective{line: snippetIndex(p.t, "line", len(p.lines)), trailing: true}

		for i, violation := range p.violations {
			if violation.line == d.line {
				d.covered = append(d.covered, i)
			}
		}

		return d
	case 1:
		if len(p.gaps) > 0 {
			return suppressionDirective{line: snippetChoice(p.t, "gap", p.gaps), misplaced: true}
		}
	case 2, 3, 4:
		targets = slices.DeleteFunc(slices.Clone(targets), func(target suppressionTarget) bool { return target.line != first })
	}

	target := snippetChoice(p.t, "target", targets)

	return suppressionDirective{line: target.line, covered: target.covered}
}

// An ignore directive suppresses the diagnostics of its line or of the
// statement after it, without the blocks and function literals in it, and
// no others.
func TestSuppressionRange(t *testing.T) {
	for _, kind := range suppressionStatements {
		t.Run(kind, func(t *testing.T) {
			rapid.Check(t, func(t *rapid.T) { checkSuppression(t, kind) })
		})
	}
}

// checkSuppression checks a directive in a function that starts with a
// statement of kind.
func checkSuppression(t *rapid.T, kind string) {
	const depth = 2

	first := 0
	p := &suppressionProgram{t: t}
	p.target(func(*[]int) {
		p.write("func test() {")

		first = len(p.lines)

		p.statement(kind, depth)
		p.block(depth, "}")
	})

	directive := p.directive(first)
	rule := snippetChoice(t, "rule", []string{"", "GOV001", "GOV002"})
	text := strings.TrimSpace("//govo:ignore " + rule)

	// Lines in want start at 1, after the package clause.
	const offset = 2

	suppressed := false

	var want []string

	for i, violation := range p.violations {
		if slices.Contains(directive.covered, i) && (rule == "" || rule == violation.rule) {
			suppressed = true
			continue
		}

		line := violation.line + offset
		if !directive.trailing && violation.line >= directive.line {
			line++
		}

		want = append(want, fmt.Sprintf("%d: %s", line, violation.rule))
	}

	switch {
	case directive.misplaced:
		want = append(want, fmt.Sprintf("%d: GOVD001", directive.line+offset))
	case !suppressed:
		want = append(want, fmt.Sprintf("%d: GOVD002", directive.line+offset))
	}

	lines := slices.Clone(p.lines)
	if directive.trailing {
		lines[directive.line] += " " + text
	} else {
		lines = slices.Insert(lines, directive.line, text)
	}

	source := "package p\n" + strings.Join(lines, "\n") + `

//govo:protect
type T int

var (
	t T
	raw int
	values chan any
)

func use(...any) (_ bool) { return }

func count(...any) (_ int) { return }

func receive(...any) (_ chan int) { return }
`

	var got []string
	for _, d := range newHarness().analyze(t, "example.com/test/p", map[string]string{"p.go": source}) {
		got = append(got, fmt.Sprintf("%d: %s", d.line, d.rule))
	}

	slices.Sort(want)
	slices.Sort(got)

	if !slices.Equal(got, want) {
		t.Fatalf("got diagnostics %q, want %q in\n%s", got, want, source)
	}
}

// An ignore directive applies to the lines and statements of its own file,
// whatever line numbers a //line directive gives them.
func TestSuppressionLineDirective(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
		want []string
	}{
		{"number beyond the last line", `
//line other.go:1000
	_ = Code(s) //govo:ignore
	//govo:ignore
	_ = Code(s)
`, nil},
		{"number of an earlier line", `
//line other.go:1
	_ = Code(s) //govo:ignore
	//govo:ignore
	_ = Code(s)
`, nil},
		{"two lines with the same number", `
//line other.go:5
	_ = Code(s)
//line other.go:5
	_ = string(c) //govo:ignore
`, []string{"5: GOV001"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := `package p

//govo:protect
type Code string

func f(s string, c Code) {` + tc.body + "}\n"

			var got []string
			for _, d := range newHarness().analyze(t, "example.com/test/p", map[string]string{"p.go": source}) {
				got = append(got, fmt.Sprintf("%d: %s", d.line, d.rule))
			}

			if !slices.Equal(got, tc.want) {
				t.Errorf("got diagnostics %q, want %q in\n%s", got, tc.want, source)
			}
		})
	}
}
