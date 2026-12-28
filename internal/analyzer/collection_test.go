package analyzer_test

import (
	"slices"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

// collectionKind is a kind of underlying type for the protected type
// Collection.
type collectionKind struct {
	name string
	raw  string
	// literal is the elements of a composite literal.
	literal string
	// elements are statements that only operate on the elements of a value.
	elements []string
	// derived are expressions that have the type of the value in the hole.
	derived []string
	// keyed is set if the type can be the key type of a map.
	keyed bool
}

var collectionKinds = []collectionKind{
	{
		name:    "slice",
		raw:     "[]int",
		literal: "{1, 2}",
		elements: []string{
			"_ = □[0]", "□[0] = 1", "_ = len(□)", "_ = cap(□)", "clear(□)", "copy(□, □)", "copy(both(□, □))",
			"_ = append(□, □...)", "for range □ {}", "for _, v := range □ { _ = v }",
		},
		derived: []string{"(□)", "□[1:]", "append(□, 1)", "append(□, □...)"},
	},
	{
		name:    "map",
		raw:     "map[int]bool",
		literal: "{1: true}",
		elements: []string{
			"_ = □[0]", "□[0] = true", "_ = len(□)", "clear(□)", "delete(□, 1)",
			"for range □ {}", "for k := range □ { _ = k }",
		},
		derived: []string{"(□)"},
	},
	{
		name:    "array",
		raw:     "[2]int",
		literal: "{1, 2}",
		elements: []string{
			"_ = □[0]", "_ = len(□)", "_ = cap(□)", "for range □ {}",
		},
		derived: []string{"(□)"},
		keyed:   true,
	},
}

// collectionValue is a generated value of the protected type Collection or,
// if raw is set, of the unnamed type with the same underlying type.
type collectionValue struct {
	snippet
	raw bool
}

// converted returns v where it is implicitly converted to Collection or, if
// raw is set, to the unnamed type.
func (v collectionValue) converted(raw bool) snippet {
	switch {
	case v.raw && !raw:
		return v.reported("GOV001", "factory")
	case !v.raw && raw:
		return v.reported("GOV002", "converter")
	}

	return v.snippet
}

// compared returns v where it is compared with others, which converts it to
// Collection if one of them has that type.
func (v collectionValue) compared(others ...collectionValue) snippet {
	protected := slices.ContainsFunc(others, func(other collectionValue) bool { return !other.raw })
	return v.converted(v.raw && !protected)
}

// collectionGenerator draws values and statements of kind from t.
type collectionGenerator struct {
	t    *rapid.T
	kind collectionKind
}

func (g collectionGenerator) typeName(raw bool) string {
	if raw {
		return g.kind.raw
	}

	return "Collection"
}

// value draws a value of Collection or, if raw is set, of the unnamed type.
func (g collectionGenerator) value(raw bool, depth int) collectionValue {
	name, variable := g.typeName(raw), map[bool]string{false: "protected", true: "raw"}[raw]

	literal := newSnippet(name + g.kind.literal)
	if !raw {
		literal = literal.reported("GOV001", "factory")
	}

	choices := []snippet{newSnippet(variable), newSnippet(variable + "Func()"), newSnippet(name + "{}"), literal}

	choice := snippetIndex(g.t, "value", len(choices)+2)
	if choice < len(choices) || depth == 0 {
		return collectionValue{choices[choice%len(choices)], raw}
	}

	if choice == len(choices) {
		// A conversion is reported at the name of its destination.
		other := g.value(!raw, depth-1)
		return collectionValue{collectionValue{newSnippet(name, "(", other.snippet, ")"), !raw}.converted(raw), raw}
	}

	// The argument that append spreads may have either type, since append only
	// copies its elements.
	derived := snippetChoice(g.t, "derived", g.kind.derived)
	first := true

	return collectionValue{fillSnippet(derived, "", func() snippet {
		if first {
			first = false
			return g.value(raw, depth-1).snippet
		}

		return g.any(depth - 1).snippet
	}), raw}
}

func (g collectionGenerator) any(depth int) collectionValue {
	return g.value(rapid.Bool().Draw(g.t, "raw"), depth)
}

// operation draws the values in statement, which only operates on elements.
func (g collectionGenerator) operation(statement string) snippet {
	return fillSnippet(statement, "", func() snippet {
		// Elements of arrays are assignable only if the array is addressable.
		if strings.HasPrefix(statement, "□[0] =") {
			return newSnippet(snippetChoice(g.t, "variable", []string{"protected", "raw"}))
		}

		// The parentheses keep a composite literal from starting a block.
		return newSnippet("(", g.any(2).snippet, ")")
	})
}

// conversion draws the values in position, which converts them to one of the
// two types.
func (g collectionGenerator) conversion(position string) snippet {
	raw := rapid.Bool().Draw(g.t, "to raw")

	return fillSnippet(position, g.typeName(raw), func() snippet { return g.any(2).converted(raw) })
}

// collectionTuplePositions are statements that convert the values of a
// multi-valued expression, the call of both, to a type.
var collectionTuplePositions = []string{
	"var _, _ TYPE = both(□, □)",
	"var v, w TYPE; v, w = both(□, □); _, _ = v, w",
	"func(TYPE, TYPE) {}(both(□, □))",
	"func(...TYPE) {}(both(□, □))",
	"type named func(TYPE, TYPE); named(nil)(both(□, □))",
	"func() (_, _ TYPE) { return both(□, □) }()",
	"_ = append(both([]TYPE(nil), □))",
}

// collectionTupleKeyPositions are the positions that need a comparable type.
var collectionTupleKeyPositions = []string{
	"delete(both(map[TYPE]bool(nil), □))",
}

// tuple draws the values in position, which converts them to one of the two
// types. Those that cross the boundary are reported at the start of the
// multi-valued expression.
func (g collectionGenerator) tuple(position string) snippet {
	raw := rapid.Bool().Draw(g.t, "to raw")
	name := g.typeName(raw)

	start := strings.Index(position, "both(")
	parts := []any{fillSnippet(position[:start], name, nil)}

	rest := fillSnippet(position[start:], name, func() snippet {
		v := g.any(2)
		parts = append(parts, collectionValue{raw: v.raw}.converted(raw))

		return v.snippet
	})

	return newSnippet(append(parts, rest)...)
}

func (g collectionGenerator) comparison() snippet {
	left, right := g.any(2), g.any(2)

	return newSnippet("_ = ", left.compared(right), " == ", right.compared(left))
}

// switchStatement draws a switch statement, which compares its tag with each
// case value.
func (g collectionGenerator) switchStatement() snippet {
	tag, first, second := g.any(2), g.any(2), g.any(2)

	// The parentheses keep a composite literal from starting a block.
	tag.snippet = newSnippet("(", tag.snippet, ")")

	return newSnippet("switch ", tag.compared(first, second), " { case ", first.compared(tag), ", ", second.compared(tag), ": }")
}

// A value crosses the boundary of a protected array, slice, or map type only
// where it is converted as a whole, with or without a conversion expression.
func TestCollectionDiagnostics(t *testing.T) {
	for _, kind := range collectionKinds {
		run := func(name string, statement func(collectionGenerator) snippet) {
			t.Run(kind.name+"/"+name, func(t *testing.T) {
				rapid.Check(t, func(t *rapid.T) {
					g := collectionGenerator{t, kind}
					g.check(statement(g))
				})
			})
		}

		positions, tuplePositions := snippetPositions, collectionTuplePositions
		if kind.keyed {
			positions = slices.Concat(positions, snippetKeyPositions)
			tuplePositions = slices.Concat(tuplePositions, collectionTupleKeyPositions)

			run("comparison", collectionGenerator.comparison)
			run("switch", collectionGenerator.switchStatement)
		}

		for _, position := range positions {
			run(position, func(g collectionGenerator) snippet { return g.conversion(position) })
		}

		for _, position := range tuplePositions {
			run(position, func(g collectionGenerator) snippet { return g.tuple(position) })
		}

		for _, statement := range kind.elements {
			run(statement, func(g collectionGenerator) snippet { return g.operation(statement) })
		}
	}
}

// check checks statement in a function with one of the markers, or none.
func (g collectionGenerator) check(statement snippet) {
	granted := map[string][]string{
		"//govo:factory\n":   {"factory"},
		"//govo:converter\n": {"converter"},
		"//govo:op\n":        {"factory", "converter"},
	}

	marker := snippetChoice(g.t, "marker", []string{"", "//govo:factory\n", "//govo:converter\n", "//govo:op\n"})
	code := newSnippet("package p\n\n", marker, "func test(Collection) (_ Collection) {\n\t", statement, "\n\treturn\n}\n")
	declarations := strings.ReplaceAll(`
//govo:protect
type Collection RAW

var (
	protected Collection
	raw RAW
)

func protectedFunc() (_ Collection) { return }

func rawFunc() (_ RAW) { return }

func both[A, B any](a A, b B) (A, B) { return a, b }
`, "RAW", g.kind.raw)

	checkSnippet(g.t, newHarness(), code, declarations, granted[marker])
}
