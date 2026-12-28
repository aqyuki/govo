package analyzer

import (
	"go/ast"
	"go/types"
	"slices"

	"golang.org/x/tools/go/analysis"
)

// protectedFact marks a protected type for the packages that import it.
//
//declscope:shared // analyzer.go declares it as the analyzer's fact type
type protectedFact struct{}

func (*protectedFact) AFact() {}

// protectedType is a type marked with //govo:protect, declared in this
// package or imported.
//
//declscope:shared // every check judges values against it
type protectedType struct {
	name *types.TypeName
	file *ast.File // nil for an imported protected type
}

//declscope:shared // state and the checker hold it
type protectedTypes struct {
	// importsFact reports whether the package that declares a type exported
	// a protectedFact for it.
	//
	//declscope:private
	importsFact func(*types.TypeName) bool
	// known holds the protected types of this package once collectProtect
	// has run, and caches the result for every other type, which is nil if
	// the type is not protected.
	//
	//declscope:private
	known map[*types.TypeName]*protectedType
}

//declscope:shared // analyzer.go creates the protectedTypes of each pass
func newProtectedTypes(pass *analysis.Pass) protectedTypes {
	return protectedTypes{
		importsFact: func(name *types.TypeName) bool { return pass.ImportObjectFact(name, new(protectedFact)) },
		known:       make(map[*types.TypeName]*protectedType),
	}
}

// lookup returns the protected type that t names, or nil.
//
//declscope:shared // every check asks it whether a type is protected
func (ts protectedTypes) lookup(t types.Type) *protectedType {
	named, ok := types.Unalias(t).(*types.Named)
	if !ok {
		return nil
	}

	name := named.Obj()

	p, ok := ts.known[name]
	if !ok {
		if ts.importsFact(name) {
			p = &protectedType{name: name}
		}

		ts.known[name] = p
	}

	return p
}

// collectProtect records the protected types that f declares, and exports a
// fact for each.
//
//declscope:shared // analyzer.go collects every file before the checks run
func (f *fileState) collectProtect() {
	for _, group := range f.syntax.Comments {
		ts, ok := f.docs[group].(*ast.TypeSpec)
		if !ok || !slices.ContainsFunc(f.directivesIn(group), validProtect) {
			continue
		}

		name, ok := f.state.pass.TypesInfo.Defs[ts.Name].(*types.TypeName)
		if !ok || name.IsAlias() {
			f.issue(ts.Name.Pos(), ruleInvalidDirective, "protect requires a defined type")
			continue
		}

		if !protectableUnderlying(name.Type()) {
			f.issue(ts.Name.Pos(), ruleInvalidDirective, "protect requires a basic, array, slice, or map underlying type")
			continue
		}

		p := &protectedType{name: name, file: f.syntax}
		f.declared = append(f.declared, p)
		f.state.protects.known[name] = p

		// Unexported types need facts too: their values can reach other
		// packages through exported functions, fields, and aliases.
		f.state.pass.ExportObjectFact(name, new(protectedFact))
	}
}

// validProtect excludes the protect directives with arguments, which
// collectDirectives reports.
func validProtect(d directive) bool {
	return d.command == directiveProtect && d.args == ""
}

func protectableUnderlying(t types.Type) bool {
	switch u := t.Underlying().(type) {
	case *types.Basic:
		return u.Info()&types.IsUntyped == 0 && u.Info()&(types.IsBoolean|types.IsNumeric|types.IsString) != 0
	case *types.Array, *types.Slice, *types.Map:
		return true
	}

	return false
}
