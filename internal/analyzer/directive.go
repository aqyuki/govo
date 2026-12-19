package analyzer

import (
	"fmt"
	"go/ast"
	"go/types"
	"slices"
	"strings"
	"unicode"
)

// Commands of //govo: directives.
//
//declscope:shared // protect.go finds protect, and diagnostics name the markers
const (
	directiveProtect   = "protect"
	directiveFactory   = "factory"
	directiveConverter = "converter"
	//declscope:private
	directiveOp     = "op"
	directiveScalar = "scalar"
	//declscope:private
	directiveIgnore = "ignore"
)

const directivePrefix = "//govo:"

// directive is a //govo: comment split into its parts.
type directive struct {
	//declscope:shared // protect.go finds protect directives by it
	command string
	//declscope:shared // protect.go accepts protect directives without arguments
	args string
	// reason is the text after the arguments in the golangci-lint
	// "// reason" form.
	reason string
}

// parseDirective parses the comment text, and reports whether it is a
// directive.
//
//declscope:shared // protect.go finds protect directives with it
func parseDirective(text string) (directive, bool) {
	body, ok := strings.CutPrefix(text, directivePrefix)
	if !ok {
		return directive{}, false
	}

	body, reason, _ := strings.Cut(body, "//")
	d := directive{command: strings.TrimSpace(body), reason: strings.TrimSpace(reason)}

	if i := strings.IndexFunc(d.command, unicode.IsSpace); i >= 0 {
		d.command, d.args = d.command[:i], strings.TrimSpace(d.command[i:])
	}

	return d, true
}

// funcDirective is a factory, converter, op, or scalar directive.
type funcDirective struct {
	directive
	comment *ast.Comment
	// fn is the function that the directive is attached to, or nil when
	// comment is not in a function's doc comment.
	fn *ast.FuncDecl
}

// directiveMarker is a protected type that a valid funcDirective names.
type directiveMarker struct {
	funcDirective
	p *protectedType
}

// collectDirectives validates the directives of f, records its ignore
// directives, and returns the permissions that the others grant to each
// function.
//
//declscope:shared // analyzer.go runs it for each file
func (s *state) collectDirectives(f *ast.File) map[*ast.FuncDecl]permissionGrant {
	var (
		scalars []funcDirective
		markers []directiveMarker
	)

	funcs := directiveFuncDocs(f)

	for _, group := range f.Comments {
		for _, comment := range group.List {
			parsed, ok := parseDirective(comment.Text)
			if !ok {
				continue
			}

			d := funcDirective{directive: parsed, comment: comment, fn: funcs[group]}

			switch d.command {
			case directiveProtect:
				if d.args != "" {
					s.issue(comment.Pos(), ruleInvalidDirective, "protect does not accept arguments", f)
				}

				if !s.protects.comments[comment] {
					s.issue(comment.Pos(), ruleInvalidDirective, "protect is not attached to a type declaration", f)
				}
			case directiveFactory, directiveConverter, directiveOp:
				markers = append(markers, s.validateDirective(f, d, func(p *protectedType) string {
					sig := s.pass.TypesInfo.TypeOf(d.fn.Name).(*types.Signature)
					return directiveShapeProblem(d.command, sig, p)
				})...)
			case directiveScalar:
				scalars = append(scalars, d)
			case directiveIgnore:
				s.parseIgnore(f, comment, d.args, d.reason)
			default:
				s.issue(comment.Pos(), ruleInvalidDirective, fmt.Sprintf("unknown govo directive %q", d.command), f)
			}
		}
	}

	// A scalar directive depends on the permission that the markers of its
	// function grant, wherever they appear in the doc comment.
	granted := directiveGrants(markers)
	for _, d := range scalars {
		markers = append(markers, s.validateDirective(f, d, func(p *protectedType) string {
			return directiveScalarProblem(p, granted[d.fn][p])
		})...)
	}

	for _, r := range redundantDirectives(markers) {
		s.issue(r.comment.Pos(), ruleRedundantDirective, r.message, f)
	}

	return directiveGrants(markers)
}

// directivePermission returns the permission that a directive with command
// grants for the types it names.
func directivePermission(command string) permission {
	switch command {
	case directiveFactory:
		return permissionConstruct
	case directiveConverter:
		return permissionExtract
	case directiveOp:
		return permissionConstruct | permissionExtract
	case directiveScalar:
		return permissionScale
	}

	return 0
}

// directiveGrants returns the permissions that markers grant to each
// function.
func directiveGrants(markers []directiveMarker) map[*ast.FuncDecl]permissionGrant {
	grants := make(map[*ast.FuncDecl]permissionGrant)

	for _, m := range markers {
		if grants[m.fn] == nil {
			grants[m.fn] = make(permissionGrant)
		}

		grants[m.fn][m.p] |= directivePermission(m.command)
	}

	return grants
}

// directiveRedundancy says why the directive in comment is redundant for
// one of the types it names.
type directiveRedundancy struct {
	comment *ast.Comment
	message string
}

// redundantDirectives returns the types that a directive names for a
// function whose other directives already grant the same permission: a
// marker or scalar that repeats the same type, and a factory or converter
// of a type that an op of the function names. The markers of each command
// are in source order, so the later of two repetitions is returned. Each
// type is returned at most once per directive.
func redundantDirectives(markers []directiveMarker) []directiveRedundancy {
	var redundant []directiveRedundancy

	for i, m := range markers {
		same := func(command string) func(directiveMarker) bool {
			return func(o directiveMarker) bool { return o.fn == m.fn && o.p == m.p && o.command == command }
		}

		r := directiveRedundancy{comment: m.comment}

		switch {
		case (m.command == directiveFactory || m.command == directiveConverter) && slices.ContainsFunc(markers, same(directiveOp)):
			r.message = fmt.Sprintf("%s: %s is already permitted by op %[2]s", m.command, m.p.name.Name())
		case slices.ContainsFunc(markers[:i], same(m.command)):
			r.message = fmt.Sprintf("%s: %s is named more than once for this function", m.command, m.p.name.Name())
		default:
			continue
		}

		if !slices.Contains(redundant, r) {
			redundant = append(redundant, r)
		}
	}

	return redundant
}

// directiveFuncDocs maps the doc comment of each function declared in f
// to the function, so that a directive finds the function it is attached
// to from its comment group.
func directiveFuncDocs(f *ast.File) map[*ast.CommentGroup]*ast.FuncDecl {
	funcs := make(map[*ast.CommentGroup]*ast.FuncDecl)

	for _, decl := range f.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && fn.Doc != nil {
			funcs[fn.Doc] = fn
		}
	}

	return funcs
}

// validateDirective returns the types that d, a directive in f, names and
// that problem accepts. problem returns why d cannot apply to a type, or ""
// if it can. Each type that is left out is reported.
func (s *state) validateDirective(f *ast.File, d funcDirective, problem func(*protectedType) string) []directiveMarker {
	if d.fn == nil {
		s.issue(d.comment.Pos(), ruleInvalidDirective, d.command+" requires a function or method", f)
		return nil
	}

	protected := s.protects.byFile[f]

	names := strings.Fields(d.args)
	if len(names) == 0 {
		if len(protected) != 1 {
			s.issue(d.comment.Pos(), ruleInvalidDirective, d.command+" requires a type name unless this file declares exactly one protected type", f)
			return nil
		}

		names = []string{protected[0].name.Name()}
	}

	// The names are resolved before any type is checked, so unknown names
	// are reported first.
	var targets []*protectedType

	for _, name := range names {
		i := slices.IndexFunc(protected, func(p *protectedType) bool { return p.name.Name() == name })
		if i < 0 {
			s.issue(d.comment.Pos(), ruleInvalidDirective, fmt.Sprintf("%s: %s is not a protected type declared in this file", d.command, name), f)
			continue
		}

		targets = append(targets, protected[i])
	}

	var markers []directiveMarker

	for _, p := range targets {
		if message := problem(p); message != "" {
			s.issue(d.comment.Pos(), ruleInvalidDirective, d.command+": "+message, f)
			continue
		}

		markers = append(markers, directiveMarker{funcDirective: d, p: p})
	}

	return markers
}

// directiveShapeProblem returns why a function with signature sig cannot be
// a factory, converter, or op of p, as command says, or "" if it can. A
// function that extracts must accept p and one that constructs must return
// it.
func directiveShapeProblem(command string, sig *types.Signature, p *protectedType) string {
	granted := directivePermission(command)

	switch {
	case granted.includes(permissionExtract) && !directiveFuncAccepts(sig, p):
		return p.name.Name() + " is not accepted by this API"
	case granted.includes(permissionConstruct) && !directiveFuncReturns(sig, p):
		return p.name.Name() + " is not returned by this API"
	}

	return ""
}

// directiveScalarProblem returns why a function that has the permission
// granted for p cannot be a scalar of p, or "" if it can. Scaling yields a
// new value of a numeric type, so the function must be permitted to
// construct it.
func directiveScalarProblem(p *protectedType, granted permission) string {
	if basic, ok := p.name.Type().Underlying().(*types.Basic); !ok || basic.Info()&types.IsNumeric == 0 {
		return p.name.Name() + " does not have a numeric underlying type"
	}

	if !granted.includes(permissionConstruct) {
		return "this API is not a factory or op of " + p.name.Name()
	}

	return ""
}

// directiveFuncReturns reports whether the function a directive is attached
// to, with signature sig, returns p or an instance of it.
func directiveFuncReturns(sig *types.Signature, p *protectedType) bool {
	for v := range sig.Results().Variables() {
		if directiveNamesType(v.Type(), p) {
			return true
		}
	}

	return false
}

// directiveFuncAccepts reports whether the function a directive is attached
// to, with signature sig, takes p or *p, or an instance of it, as its
// receiver or a parameter.
func directiveFuncAccepts(sig *types.Signature, p *protectedType) bool {
	if sig.Recv() != nil && directiveFuncInput(sig.Recv().Type(), p) {
		return true
	}

	for v := range sig.Params().Variables() {
		if directiveFuncInput(v.Type(), p) {
			return true
		}
	}

	return false
}

// directiveFuncInput reports whether a receiver or parameter of type input
// takes a value of p, directly or through a pointer.
func directiveFuncInput(input types.Type, p *protectedType) bool {
	if directiveNamesType(input, p) {
		return true
	}

	ptr, ok := types.Unalias(input).(*types.Pointer)

	return ok && directiveNamesType(ptr.Elem(), p)
}

// directiveNamesType reports whether t is p or an instance of it. Any
// instance counts, whether its type arguments are type parameters of the
// function, as in List[T], or concrete types, as in List[int].
func directiveNamesType(t types.Type, p *protectedType) bool {
	named, ok := types.Unalias(t).(*types.Named)

	return ok && named.Origin().Obj() == p.name
}
