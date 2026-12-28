package analyzer_test

import (
	"fmt"
	"slices"
	"testing"

	"pgregory.net/rapid"
)

// expression is a generated expression that is either untyped or has the
// protected type Number or Flag.
type expression struct {
	snippet
	untyped bool
	// constant is set for an untyped constant.
	constant bool
}

// expressionOf returns an expression of a protected type.
func expressionOf(parts ...any) expression {
	return expression{snippet: newSnippet(parts...)}
}

func untypedExpression(constant bool, parts ...any) expression {
	return expression{snippet: newSnippet(parts...), untyped: true, constant: constant}
}

// operand returns e as an operand of an operation with a protected value.
// scaling is set for a multiplier or a divisor.
func (e expression) operand(scaling bool) snippet {
	switch {
	case !e.untyped:
		return e.snippet
	case scaling && e.constant:
		return e.reported("GOV003", "scalar")
	}

	return e.reported("GOV003", "")
}

// converted returns e where it is implicitly converted to its protected type.
func (e expression) converted(rule string) snippet {
	if e.untyped {
		return e.reported(rule, "")
	}

	return e.snippet
}

// expressionGenerator draws expressions from t.
type expressionGenerator struct{ t *rapid.T }

func (g expressionGenerator) choose(label string, choices ...func() expression) expression {
	return snippetChoice(g.t, label, choices)()
}

func (g expressionGenerator) operator(operators ...string) string {
	return " " + snippetChoice(g.t, "operator", operators) + " "
}

func (g expressionGenerator) minMax() string {
	return snippetChoice(g.t, "function", []string{"min", "max"})
}

// untypedConstant draws an integer constant. The operators and the depth keep
// it small, so that it never overflows.
func (g expressionGenerator) untypedConstant(depth int) expression {
	literal := func() expression {
		return untypedExpression(true, snippetChoice(g.t, "literal", []string{"1", "7", "0x2", "'a'", "limit", "pkgLimit"}))
	}
	if depth == 0 {
		return literal()
	}

	inner := func() snippet { return g.untypedConstant(depth - 1).snippet }

	return g.choose("untyped constant",
		literal,
		func() expression { return untypedExpression(true, "(", inner(), ")") },
		func() expression {
			return untypedExpression(true, snippetChoice(g.t, "sign", []string{"-", "+", "^"}), "(", inner(), ")")
		},
		func() expression {
			return untypedExpression(true, "(", inner(), g.operator("+", "-", "*"), inner(), ")")
		},
		func() expression { return untypedExpression(true, "(", inner(), " << 2)") },
		func() expression {
			return untypedExpression(true, g.minMax(), "(", inner(), ", ", inner(), ")")
		},
	)
}

// untypedNumber draws an untyped numeric expression that is not constant,
// which shifts an untyped constant by a variable.
func (g expressionGenerator) untypedNumber(depth int) expression {
	shift := func() expression {
		return untypedExpression(false, "(", g.untypedConstant(max(depth-1, 0)).snippet, g.operator("<<", ">>"), "shift)")
	}
	if depth == 0 {
		return shift()
	}

	inner := func() snippet { return g.untypedNumber(depth - 1).snippet }

	return g.choose("untyped number",
		shift,
		func() expression { return untypedExpression(false, "-(", inner(), ")") },
		func() expression { return untypedExpression(false, "(", inner(), g.operator("+", "&"), inner(), ")") },
		func() expression {
			return untypedExpression(false, "(", g.untypedConstant(depth-1).snippet, g.operator("+", "*"), inner(), ")")
		},
	)
}

// number draws an expression that has the type Number or takes it from its
// context.
func (g expressionGenerator) number(depth int) expression {
	return g.choose("number",
		func() expression { return g.untypedConstant(depth) },
		func() expression { return g.untypedNumber(depth) },
		func() expression { return g.typedNumber(depth) },
	)
}

func (g expressionGenerator) typedNumber(depth int) expression {
	variable := func() expression {
		return expressionOf(snippetChoice(g.t, "variable", []string{"n", "first", "*pointer", "numbers[0]"}))
	}
	if depth == 0 {
		return variable()
	}

	inner := func() snippet { return g.typedNumber(depth - 1).snippet }
	number := func() expression { return g.number(depth - 1) }

	return g.choose("typed number",
		variable,
		func() expression { return expressionOf("-(", inner(), ")") },
		func() expression { return expressionOf("(", inner(), g.operator("+", "-", "*"), inner(), ")") },
		func() expression {
			return expressionOf("(", inner(), g.operator("+", "-", "&"), number().operand(false), ")")
		},
		func() expression {
			return expressionOf("(", number().operand(false), g.operator("+", "|"), inner(), ")")
		},
		func() expression { return expressionOf("(", inner(), " * ", number().operand(true), ")") },
		func() expression { return expressionOf("(", number().operand(true), " * ", inner(), ")") },
		// Only literals are divisors, since other constants may be zero.
		func() expression {
			return expressionOf("(n / ", g.untypedConstant(0).operand(true), ")")
		},
		func() expression { return expressionOf("(", number().operand(false), " / n)") },
		// A shift count never takes the type of the shifted operand.
		func() expression { return expressionOf("(", inner(), g.operator("<<", ">>"), "2)") },
		func() expression { return expressionOf("(", inner(), g.operator("<<", ">>"), "shift)") },
		func() expression {
			return expressionOf(g.minMax(), "(", inner(), ", ", number().converted("GOV001"), ")")
		},
		func() expression {
			return expressionOf(g.minMax(), "(", number().converted("GOV001"), ", ", inner(), ")")
		},
		func() expression { return expressionOf(newSnippet("Number(raw)").reported("GOV001", "factory")) },
		// With a constant of type Number, a call of min or max can be constant.
		func() expression {
			return expressionOf(newSnippet("Number(", g.untypedConstant(depth-1).snippet, ")").reported("GOV001", "factory"))
		},
		func() expression {
			return expressionOf(newSnippet("Number(", g.untypedNumber(depth-1).snippet, ")").reported("GOV001", "factory"))
		},
		func() expression {
			return expressionOf(newSnippet("Number(", newSnippet("int(", inner(), ")").reported("GOV002", "converter"), ")").reported("GOV001", "factory"))
		},
		func() expression { return expressionOf("Number(", inner(), ")") },
	)
}

// comparison draws a comparison, whose result is an untyped boolean even for
// typed operands.
func (g expressionGenerator) comparison(depth int) expression {
	ordered := func() string { return g.operator("==", "!=", "<", "<=", ">", ">=") }
	equal := func() string { return g.operator("==", "!=") }
	inner := max(depth-1, 0)

	return g.choose("comparison",
		func() expression { return untypedExpression(false, "(raw", ordered(), "raw)") },
		func() expression {
			return untypedExpression(false, "(raw", ordered(), g.untypedConstant(inner).snippet, ")")
		},
		func() expression {
			return untypedExpression(false, "(", g.typedNumber(inner).snippet, ordered(), g.number(inner).operand(false), ")")
		},
		func() expression {
			return untypedExpression(false, "(", g.number(inner).operand(false), ordered(), g.typedNumber(inner).snippet, ")")
		},
		func() expression {
			return untypedExpression(false, "(", g.typedFlag(inner).snippet, equal(), g.flag(inner).operand(false), ")")
		},
		func() expression { return untypedExpression(false, "(numbers == nil)") },
	)
}

func (g expressionGenerator) untypedFlag(depth int) expression {
	literal := func() expression {
		return untypedExpression(true, snippetChoice(g.t, "literal", []string{"true", "false", "enabled"}))
	}
	if depth == 0 {
		return literal()
	}

	inner := func() snippet { return g.untypedFlag(depth - 1).snippet }

	return g.choose("untyped flag",
		literal,
		func() expression { return g.comparison(depth) },
		func() expression { return untypedExpression(false, "!", inner()) },
		func() expression { return untypedExpression(false, "(", inner(), g.operator("&&", "||"), inner(), ")") },
	)
}

// flag draws an expression that has the type Flag or takes it from its
// context.
func (g expressionGenerator) flag(depth int) expression {
	return g.choose("flag",
		func() expression { return g.untypedFlag(depth) },
		func() expression { return g.typedFlag(depth) },
	)
}

func (g expressionGenerator) typedFlag(depth int) expression {
	if depth == 0 {
		return expressionOf("f")
	}

	inner := func() snippet { return g.typedFlag(depth - 1).snippet }

	return g.choose("typed flag",
		func() expression { return expressionOf("f") },
		func() expression { return expressionOf("!", inner()) },
		func() expression {
			return expressionOf("(", inner(), g.operator("&&", "||"), g.flag(depth-1).operand(false), ")")
		},
		func() expression {
			return expressionOf("(", g.flag(depth-1).operand(false), g.operator("&&", "||"), inner(), ")")
		},
		func() expression {
			return expressionOf(newSnippet("Flag(", g.untypedFlag(depth-1).snippet, ")").reported("GOV001", "factory"))
		},
	)
}

// commaOK draws a comma-ok expression, whose first value has the type Flag and
// whose second value is an untyped boolean.
func (g expressionGenerator) commaOK(depth int) expression {
	receive := func() expression { return untypedExpression(false, "<-received") }
	if depth == 0 {
		return receive()
	}

	return g.choose("comma-ok expression",
		receive,
		func() expression {
			return untypedExpression(false, "flags[", g.number(depth-1).converted("GOV001"), "]")
		},
		func() expression { return untypedExpression(false, "any(", g.flag(depth-1).snippet, ").(Flag)") },
		func() expression { return untypedExpression(false, "(", g.commaOK(depth-1).snippet, ")") },
	)
}

// expressionPosition is a statement that converts each value it holds to the
// protected type typeName.
type expressionPosition struct {
	code     string
	typeName string
	// value draws a value of the statement.
	value func(g expressionGenerator, depth int) expression
	// rule is the one that an untyped value there violates.
	rule string
	// scaling is set if the value is a multiplier.
	scaling bool
}

// expressionCommaOKPositions are statements that convert the second value of a
// comma-ok expression to a type.
var expressionCommaOKPositions = []string{
	"var _, _ TYPE = □",
	"_, *new(TYPE) = □",
	"var ok TYPE; v, ok := □; _, _ = v, ok",
	"if _, *new(TYPE) = □; true {}",
}

func expressionPositions() []expressionPosition {
	number, flag, commaOK := expressionGenerator.number, expressionGenerator.flag, expressionGenerator.commaOK

	var positions []expressionPosition

	for _, code := range slices.Concat(snippetPositions, snippetKeyPositions) {
		positions = append(positions, expressionPosition{code: code, typeName: "Number", value: number, rule: "GOV001"})
	}

	for _, code := range snippetPositions {
		positions = append(positions, expressionPosition{code: code, typeName: "Flag", value: flag, rule: "GOV001"})
	}

	for _, code := range expressionCommaOKPositions {
		positions = append(positions, expressionPosition{code: code, typeName: "Flag", value: commaOK, rule: "GOV001"})
	}

	for _, code := range []string{"n += □", "n -= □", "n &= □", "_ = n == □", "switch n { case □: }"} {
		positions = append(positions, expressionPosition{code: code, typeName: "Number", value: number, rule: "GOV003"})
	}

	return append(positions, expressionPosition{code: "n *= □", typeName: "Number", value: number, rule: "GOV003", scaling: true})
}

// statement draws the values in position.
func (g expressionGenerator) statement(position expressionPosition) snippet {
	const depth = 3

	return fillSnippet(position.code, position.typeName, func() snippet {
		value := position.value(g, depth)
		if position.scaling {
			return value.operand(true)
		}

		return value.converted(position.rule)
	})
}

// expressionDeclaration is a way to declare the protected types Number and
// Flag. The markers of a function name numberName and flagName.
type expressionDeclaration struct {
	name       string
	types      string
	numberName string
	flagName   string
	// dependency is the source of the package dep that types imports.
	dependency string
}

var expressionDeclarations = []expressionDeclaration{
	{
		name:       "defined types",
		types:      "//govo:protect\ntype Number int\n\n//govo:protect\ntype Flag bool\n",
		numberName: "Number",
		flagName:   "Flag",
	},
	{
		name:       "aliases",
		types:      "//govo:protect\ntype number int\n\n//govo:protect\ntype flag bool\n\ntype middle = number\n\ntype (\n\tNumber = middle\n\tFlag = flag\n)\n",
		numberName: "number",
		flagName:   "flag",
	},
	{
		name:       "instances of generic types",
		types:      "//govo:protect\ntype number[E any] int\n\n//govo:protect\ntype flag[E any] bool\n\ntype (\n\tNumber = number[string]\n\tFlag = flag[int]\n)\n",
		numberName: "number",
		flagName:   "flag",
	},
	{
		name:       "types of another package",
		types:      "type (\n\tNumber = dep.Number\n\tFlag = dep.Flag\n)\n",
		dependency: "package dep\n\n//govo:protect\ntype Number int\n\n//govo:protect\ntype flag bool\n\ntype Flag = flag\n",
	},
}

// expressionVariables are the operands of the generated expressions.
const expressionVariables = `
const (
	limit = 3
	pkgLimit = limit + 1
	enabled = !false
)

var (
	n Number
	f Flag
	raw int
	shift uint
	pointer = &n
	numbers []Number
	first = numbers[0]
	flags map[Number]Flag
	received chan Flag
)
`

// Every untyped expression that takes a protected type from its context is
// reported once, at its start, and nothing else in the code is, however the
// type is declared.
func TestExpressionDiagnostics(t *testing.T) {
	for _, position := range expressionPositions() {
		t.Run(position.typeName+"/"+position.code, func(t *testing.T) {
			rapid.Check(t, func(t *rapid.T) { checkExpression(t, position) })
		})
	}
}

func checkExpression(t *rapid.T, position expressionPosition) {
	declaration := snippetChoice(t, "declaration", expressionDeclarations)

	var granted []string

	signature := "func test() {\n"

	// Markers name types declared in the same file.
	if declaration.dependency == "" && rapid.Bool().Draw(t, "marked") {
		granted = []string{"factory", "converter", "scalar"}
		signature = fmt.Sprintf("//govo:op %[1]s %[2]s\n//govo:scalar %[1]s\nfunc test(Number, Flag) (_ Number, _ Flag) {\n", declaration.numberName, declaration.flagName)
	}

	header := "package p\n\n"
	if declaration.dependency != "" {
		header += "import \"dep\"\n\n"
	}

	code := newSnippet(header, signature, "\t", expressionGenerator{t}.statement(position), "\n\treturn\n}\n")
	h := newHarness()

	if declaration.dependency != "" {
		h.analyze(t, "dep", map[string]string{"dep.go": declaration.dependency})
	}

	checkSnippet(t, h, code, "\n"+declaration.types+expressionVariables, granted)
}

// The same code has no diagnostics if its types are not protected.
func TestExpressionWithoutProtectedTypes(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		position := snippetChoice(t, "position", expressionPositions())
		code := newSnippet("package p\n\nfunc test() {\n\t", expressionGenerator{t}.statement(position).code, "\n}\n")
		checkSnippet(t, newHarness(), code, "\ntype Number int\n\ntype Flag bool\n"+expressionVariables, nil)
	})
}
