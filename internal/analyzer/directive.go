package analyzer

import (
	"fmt"
	"go/ast"
	"strings"
	"unicode"
)

//declscope:shared // protect.go and marker.go tell directives apart by them, and the diagnostics of the checks name them
const (
	directiveProtect   = "protect"
	directiveFactory   = "factory"
	directiveConverter = "converter"
	directiveOp        = "op"
	directiveScalar    = "scalar"
	//declscope:private
	directiveIgnore = "ignore"
)

const directivePrefix = "//govo:"

// directive is a //govo: comment split into its parts.
//
//declscope:shared // protect.go, marker.go, and ignore.go handle the directives of their commands
type directive struct {
	comment *ast.Comment
	// decl is the function or type that the directive is attached to: its
	// doc comment contains the directive. It is nil if there is none.
	decl    ast.Node
	command string
	args    string
	// reason is the text after the arguments in the golangci-lint
	// "// reason" form.
	reason string
}

//declscope:shared // protect.go finds protect directives with it
func (f *fileState) directivesIn(group *ast.CommentGroup) []directive {
	var directives []directive

	for _, comment := range group.List {
		body, ok := strings.CutPrefix(comment.Text, directivePrefix)
		if !ok {
			continue
		}

		body, reason, _ := strings.Cut(body, "//")
		d := directive{
			comment: comment,
			decl:    f.docs[group],
			command: strings.TrimSpace(body),
			reason:  strings.TrimSpace(reason),
		}

		if i := strings.IndexFunc(d.command, unicode.IsSpace); i >= 0 {
			d.command, d.args = d.command[:i], strings.TrimSpace(d.command[i:])
		}

		directives = append(directives, d)
	}

	return directives
}

//declscope:shared // marker.go and ignore.go validate the directives of their commands
func (f *fileState) rejectDirective(d directive, message string) {
	f.issue(d.comment.Pos(), ruleInvalidDirective, message)
}

// collectDirectives validates the directives of f, records its ignore
// directives, and returns the permissions that the markers grant to each
// function.
//
//declscope:shared // analyzer.go runs it for each file
func (f *fileState) collectDirectives() map[*ast.FuncDecl]permissionGrant {
	var (
		markers []marker
		scalars []directive
	)

	for _, group := range f.syntax.Comments {
		for _, d := range f.directivesIn(group) {
			switch d.command {
			case directiveProtect:
				if d.args != "" {
					f.rejectDirective(d, "protect does not accept arguments")
				}

				if _, ok := d.decl.(*ast.TypeSpec); !ok {
					f.rejectDirective(d, "protect is not attached to a type declaration")
				}
			case directiveFactory, directiveConverter, directiveOp:
				markers = append(markers, f.validateMarker(d)...)
			case directiveScalar:
				scalars = append(scalars, d)
			case directiveIgnore:
				f.parseIgnore(d)
			default:
				f.rejectDirective(d, fmt.Sprintf("unknown govo directive %q", d.command))
			}
		}
	}

	// A scalar directive depends on the permission that the other markers of
	// its function grant, wherever they appear in the doc comment.
	granted := markerGrants(markers)
	for _, d := range scalars {
		markers = append(markers, f.validateScalarMarker(d, granted)...)
	}

	f.checkRedundantMarkers(markers)

	return markerGrants(markers)
}
