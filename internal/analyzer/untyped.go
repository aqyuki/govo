package analyzer

import (
	"go/ast"
	"go/token"
	"go/types"
)

// untyped reports whether expr is untyped before it is converted to the
// type of its context. go/types records that contextual type, which may be
// a protected type, so the expression's ingredients are inspected instead.
// Besides untyped constants, comparisons and shifts of untyped constants by
// non-constant counts produce untyped values.
//
//declscope:shared // the checks of operands and conversions consult it
func untyped(info *types.Info, expr ast.Expr) bool {
	if _, ok := info.Types[expr]; !ok {
		return false
	}

	switch e := expr.(type) {
	case *ast.BasicLit:
		return true
	case *ast.ParenExpr:
		return untyped(info, e.X)
	case *ast.UnaryExpr:
		switch e.Op {
		case token.ADD, token.SUB, token.XOR, token.NOT:
			return untyped(info, e.X)
		}
	case *ast.BinaryExpr:
		switch e.Op {
		case token.EQL, token.NEQ, token.LSS, token.LEQ, token.GTR, token.GEQ:
			// A comparison yields an untyped boolean, even for typed operands.
			return true
		case token.SHL, token.SHR:
			// A shift has the type of its left operand.
			return untyped(info, e.X)
		}

		return untyped(info, e.X) && untyped(info, e.Y)
	case *ast.Ident:
		// Also covers the predeclared true, false, and iota.
		return untypedConstantIdent(info, e)
	case *ast.SelectorExpr:
		// A named constant declared in another package.
		return untypedConstantIdent(info, e.Sel)
	case *ast.CallExpr:
		return untypedBuiltinCall(info, e)
	}

	return false
}

func untypedConstantIdent(info *types.Info, id *ast.Ident) bool {
	obj, ok := info.Uses[id].(*types.Const)
	if !ok {
		return false
	}

	basic, ok := obj.Type().(*types.Basic)

	return ok && basic.Info()&types.IsUntyped != 0
}

// untypedBuiltinCall reports whether c is a call of a built-in function
// whose result is an untyped constant when all of its arguments are.
// Other constant calls, such as len or unsafe.Sizeof, have typed results.
func untypedBuiltinCall(info *types.Info, c *ast.CallExpr) bool {
	if info.Types[c].Value == nil {
		return false
	}

	builtin := builtinOf(info, c.Fun)
	if builtin == nil {
		return false
	}

	switch builtin.Name() {
	case "min", "max", "real", "imag", "complex":
	default:
		return false
	}

	for _, arg := range c.Args {
		if !untyped(info, arg) {
			return false
		}
	}

	return len(c.Args) > 0
}
