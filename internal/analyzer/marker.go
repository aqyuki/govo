package analyzer

import (
	"fmt"
	"go/ast"
	"go/types"
	"slices"
	"strings"
)

// marker is a protected type that a valid factory, converter, op, or scalar
// directive names.
//
//declscope:shared // directive.go lists the markers of a file
type marker struct {
	directive
	//declscope:private
	p *protectedType
}

var markerPermissions = map[string]permission{
	directiveFactory:   permissionConstruct,
	directiveConverter: permissionExtract,
	directiveOp:        permissionConstruct | permissionExtract,
	directiveScalar:    permissionScale,
}

// validateMarker returns the markers of d, a factory, converter, or op. Its
// function must accept the types that it may extract from and return those
// that it may construct.
//
//declscope:shared // directive.go validates each factory, converter, and op with it
func (f *fileState) validateMarker(d directive) []marker {
	return f.markersOf(d, func(fn *ast.FuncDecl, p *protectedType) string {
		sig := f.state.pass.TypesInfo.TypeOf(fn.Name).(*types.Signature)
		permits := markerPermissions[d.command]

		switch {
		case permits.includes(permissionExtract) && !markerFuncAccepts(sig, p):
			return p.name.Name() + " is not accepted by this API"
		case permits.includes(permissionConstruct) && !markerFuncReturns(sig, p):
			return p.name.Name() + " is not returned by this API"
		}

		return ""
	})
}

// validateScalarMarker returns the markers of d, a scalar. Scaling yields a
// new value of the type, so granted, which holds what the other markers
// permit, must let its function construct one.
//
//declscope:shared // directive.go validates each scalar with it
func (f *fileState) validateScalarMarker(d directive, granted map[*ast.FuncDecl]permissionGrant) []marker {
	return f.markersOf(d, func(fn *ast.FuncDecl, p *protectedType) string {
		if basic, ok := p.name.Type().Underlying().(*types.Basic); !ok || basic.Info()&types.IsNumeric == 0 {
			return p.name.Name() + " does not have a numeric underlying type"
		}

		if !granted[fn][p].includes(permissionConstruct) {
			return "this API is not a factory or op of " + p.name.Name()
		}

		return ""
	})
}

// markersOf returns the markers of d for the types that it names. It leaves
// out and reports each type for which problem returns why d cannot apply to
// it.
func (f *fileState) markersOf(d directive, problem func(*ast.FuncDecl, *protectedType) string) []marker {
	fn, ok := d.decl.(*ast.FuncDecl)
	if !ok {
		f.rejectDirective(d, d.command+" requires a function or method")
		return nil
	}

	var markers []marker

	for _, p := range f.markerTargets(d) {
		if message := problem(fn, p); message != "" {
			f.rejectDirective(d, d.command+": "+message)
			continue
		}

		markers = append(markers, marker{directive: d, p: p})
	}

	return markers
}

//declscope:shared // directive.go derives the permissions of each function from its markers
func markerGrants(markers []marker) map[*ast.FuncDecl]permissionGrant {
	grants := make(map[*ast.FuncDecl]permissionGrant)

	for _, m := range markers {
		fn := m.decl.(*ast.FuncDecl)
		if grants[fn] == nil {
			grants[fn] = make(permissionGrant)
		}

		grants[fn][m.p] |= markerPermissions[m.command]
	}

	return grants
}

// checkRedundantMarkers reports the markers that permit nothing beyond the
// others of their function: a factory or converter of a type that an op
// names, and a repetition of a command for a type. The markers of a command
// are in source order, so the later of two repetitions is reported. A
// directive is reported once for a type, however often it repeats it.
//
//declscope:shared // directive.go runs it when the markers of a file are known
func (f *fileState) checkRedundantMarkers(markers []marker) {
	reported := make(map[marker]bool)

	for i, m := range markers {
		same := func(command string) func(marker) bool {
			return func(o marker) bool { return o.decl == m.decl && o.p == m.p && o.command == command }
		}

		var message string

		switch {
		case (m.command == directiveFactory || m.command == directiveConverter) && slices.ContainsFunc(markers, same(directiveOp)):
			message = fmt.Sprintf("%s: %s is already permitted by op %[2]s", m.command, m.p.name.Name())
		case slices.ContainsFunc(markers[:i], same(m.command)):
			message = fmt.Sprintf("%s: %s is named more than once for this function", m.command, m.p.name.Name())
		}

		if message != "" && !reported[m] {
			reported[m] = true
			f.issue(m.comment.Pos(), ruleRedundantDirective, message)
		}
	}
}

// markerTargets returns the types that d names, or the only protected type of
// f if d names none. It leaves out and reports the names of other types.
func (f *fileState) markerTargets(d directive) []*protectedType {
	names := strings.Fields(d.args)
	if len(names) == 0 {
		if len(f.declared) != 1 {
			f.rejectDirective(d, d.command+" requires a type name unless this file declares exactly one protected type")
			return nil
		}

		return f.declared
	}

	var targets []*protectedType

	for _, name := range names {
		i := slices.IndexFunc(f.declared, func(p *protectedType) bool { return p.name.Name() == name })
		if i < 0 {
			f.rejectDirective(d, fmt.Sprintf("%s: %s is not a protected type declared in this file", d.command, name))
			continue
		}

		targets = append(targets, f.declared[i])
	}

	return targets
}

// markerFuncAccepts reports whether a function with signature sig takes a value
// of p, directly or through a pointer, as its receiver or a parameter.
func markerFuncAccepts(sig *types.Signature, p *protectedType) bool {
	accepts := func(v *types.Var) bool {
		if markerNamesType(v.Type(), p) {
			return true
		}

		ptr, ok := types.Unalias(v.Type()).(*types.Pointer)

		return ok && markerNamesType(ptr.Elem(), p)
	}

	if sig.Recv() != nil && accepts(sig.Recv()) {
		return true
	}

	for v := range sig.Params().Variables() {
		if accepts(v) {
			return true
		}
	}

	return false
}

func markerFuncReturns(sig *types.Signature, p *protectedType) bool {
	for v := range sig.Results().Variables() {
		if markerNamesType(v.Type(), p) {
			return true
		}
	}

	return false
}

// markerNamesType reports whether t is p or an instance of it. Any instance
// counts, whether its type arguments are type parameters of the function, as
// in List[T], or concrete types, as in List[int].
func markerNamesType(t types.Type, p *protectedType) bool {
	named, ok := types.Unalias(t).(*types.Named)

	return ok && named.Origin().Obj() == p.name
}
