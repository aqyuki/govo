package analyzer

import (
	"go/ast"
	"go/token"

	"golang.org/x/tools/go/ast/edge"
	"golang.org/x/tools/go/ast/inspector"
)

// nextIgnoreTarget returns the declaration, spec, or statement that
// immediately follows comment in the innermost list of them that contains
// comment. It reports false when the list has no such element or comment is
// inside an element, such as between the arguments of a call or at the end of
// a block.
//
//declscope:shared // ignore.go finds what a directive on its own line covers
func nextIgnoreTarget(file inspector.Cursor, comment *ast.Comment) (inspector.Cursor, bool) {
	parent, list := ignoreTargetList(file, comment)

	// The first element that does not end before comment follows or contains it.
	for child := range parent.Children() {
		if child.ParentEdgeKind() == list && child.Node().End() > comment.Pos() {
			return child, child.Node().Pos() > comment.End()
		}
	}

	return inspector.Cursor{}, false
}

// ignoreTargetList returns the innermost declaration list, spec group, block,
// or case clause of file that contains comment, as the parent of its elements
// and the edge that leads to them.
func ignoreTargetList(file inspector.Cursor, comment *ast.Comment) (inspector.Cursor, edge.Kind) {
	if inner, ok := file.FindByPos(comment.Pos(), comment.End()); ok {
		for cursor := range inner.Enclosing() {
			switch n := cursor.Node().(type) {
			case *ast.GenDecl:
				if n.Lparen.IsValid() {
					return cursor, edge.GenDecl_Specs
				}
			case *ast.BlockStmt:
				return cursor, edge.BlockStmt_List
			case *ast.CaseClause:
				return cursor, edge.CaseClause_Body
			case *ast.CommClause:
				return cursor, edge.CommClause_Body
			}
		}
	}

	return file, edge.File_Decls
}

// ignoreTargetCovers reports whether a directive before target applies to a
// diagnostic at pos, which is after the directive.
//
//declscope:shared // ignore.go matches diagnostics against directives with it
func ignoreTargetCovers(target inspector.Cursor, pos token.Pos) bool {
	if pos > target.Node().End() {
		return false
	}

	// Comments between the directive and its target, such as the other
	// directives in a doc comment, are covered, too.
	if pos < target.Node().Pos() {
		return true
	}

	// A label does not change which statement the directive covers.
	for {
		if _, ok := target.Node().(*ast.LabeledStmt); !ok {
			break
		}

		target = target.ChildAt(edge.LabeledStmt_Stmt, -1)
	}

	// Bodies of function literals in the target are blocks, too.
	return inIgnoreTargetHeader(target.Node(), pos) && !inIgnoreTargetFuncLitBody(target, pos)
}

// inIgnoreTargetHeader reports whether pos, which is inside target, is
// outside the body of a statement or declaration that has one.
func inIgnoreTargetHeader(target ast.Node, pos token.Pos) bool {
	var body *ast.BlockStmt

	switch n := target.(type) {
	case *ast.CaseClause:
		return pos < n.Colon
	case *ast.CommClause:
		return pos < n.Colon
	case *ast.IfStmt:
		body = n.Body
	case *ast.ForStmt:
		body = n.Body
	case *ast.RangeStmt:
		body = n.Body
	case *ast.SwitchStmt:
		body = n.Body
	case *ast.TypeSwitchStmt:
		body = n.Body
	case *ast.SelectStmt:
		body = n.Body
	case *ast.FuncDecl:
		body = n.Body
	case *ast.BlockStmt:
		return false
	default:
		return true
	}

	return body == nil || pos < body.Lbrace
}

func inIgnoreTargetFuncLitBody(target inspector.Cursor, pos token.Pos) bool {
	// The range [pos, pos+1) selects the node that holds the token at pos,
	// not one that ends there.
	inner, ok := target.FindByPos(pos, pos+1)
	if !ok {
		return false
	}

	for cursor := range inner.Enclosing((*ast.FuncLit)(nil)) {
		if !target.Contains(cursor) {
			break
		}

		if pos >= cursor.Node().(*ast.FuncLit).Body.Lbrace {
			return true
		}
	}

	return false
}
