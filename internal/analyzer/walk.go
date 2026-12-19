package analyzer

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"

	"golang.org/x/tools/go/ast/edge"
	"golang.org/x/tools/go/ast/inspector"
)

// walkedNodes are the node types that walkNode checks.
var walkedNodes = []ast.Node{
	(*ast.FuncLit)(nil),
	(*ast.CallExpr)(nil),
	(*ast.GenDecl)(nil),
	(*ast.AssignStmt)(nil),
	(*ast.IncDecStmt)(nil),
	(*ast.ReturnStmt)(nil),
	(*ast.CompositeLit)(nil),
	(*ast.SendStmt)(nil),
	(*ast.IndexExpr)(nil),
	(*ast.BinaryExpr)(nil),
	(*ast.SwitchStmt)(nil),
}

// walkFile checks the declarations of the file at file, each with the
// permission that grants holds for it.
//
//declscope:shared // analyzer.go runs it for each file
func (c checker) walkFile(file inspector.Cursor, grants map[*ast.FuncDecl]permissionGrant) {
	for decl := range file.Children() {
		inner := c
		if fn, ok := decl.Node().(*ast.FuncDecl); ok {
			inner.granted = grants[fn]
			inner.signature, _ = c.info.TypeOf(fn.Name).(*types.Signature)
		}

		inner.walkNode(decl)
	}
}

func (c checker) walkNode(root inspector.Cursor) {
	root.Inspect(walkedNodes, func(cursor inspector.Cursor) bool {
		switch n := cursor.Node().(type) {
		case *ast.FuncLit:
			inner := c
			inner.signature, _ = c.info.TypeOf(n).(*types.Signature)
			inner.walkNode(cursor.ChildAt(edge.FuncLit_Body, -1))

			return false

		case *ast.CallExpr:
			c.walkCall(n)

		case *ast.GenDecl:
			switch n.Tok {
			case token.VAR:
				c.walkVarDecl(n)
			case token.CONST:
				c.walkConstDecl(n)

				// The type declaration file may declare protected constants
				// with explicit conversions, as in const A = Code("A").
				inner := c
				inner.inConst = true

				for spec := range cursor.Children() {
					inner.walkNode(spec)
				}

				return false
			}

		case *ast.AssignStmt:
			c.walkAssign(n)

		case *ast.IncDecStmt:
			c.checkIncDecOperation(n)

		case *ast.ReturnStmt:
			var targets []types.Type
			for result := range c.signature.Results().Variables() {
				targets = append(targets, result.Type())
			}

			c.walkAssignedValues(n.Results, targets)

		case *ast.CompositeLit:
			c.walkComposite(n)

		case *ast.SendStmt:
			if t := c.info.TypeOf(n.Chan); t != nil {
				if ch, ok := t.Underlying().(*types.Chan); ok {
					c.checkImplicitConversion(n.Value, ch.Elem(), ruleConstruction)
				}
			}

		case *ast.IndexExpr:
			if t := c.info.TypeOf(n.X); t != nil {
				if m, ok := t.Underlying().(*types.Map); ok {
					c.checkImplicitConversion(n.Index, m.Key(), ruleConstruction)
				}
			}

		case *ast.BinaryExpr:
			c.checkBinaryOperation(n)

		case *ast.SwitchStmt:
			c.checkSwitchOperation(n)
		}

		return true
	})
}

func (c checker) walkAssign(n *ast.AssignStmt) {
	switch n.Tok {
	case token.ASSIGN, token.DEFINE:
		targets := make([]types.Type, len(n.Lhs))
		for i, lhs := range n.Lhs {
			targets[i] = c.info.TypeOf(lhs)
		}

		c.walkAssignedValues(n.Rhs, targets)
	case token.SHL_ASSIGN, token.SHR_ASSIGN:
		// A shift count never takes the type of the shifted operand.
	default:
		scaling := n.Tok == token.MUL_ASSIGN || n.Tok == token.QUO_ASSIGN
		c.checkOperationOperand(n.Rhs[0], c.info.TypeOf(n.Lhs[0]), scaling)
	}
}

// walkAssignedValues checks values where they are assigned to targets,
// either one to one or from a single multi-valued expression.
func (c checker) walkAssignedValues(values []ast.Expr, targets []types.Type) {
	if len(values) == 1 && len(targets) > 1 {
		c.checkTupleConversion(values[0], targets)
		return
	}

	for i, value := range values {
		c.checkImplicitConversion(value, targets[i], ruleConstruction)
	}
}

func (c checker) walkCall(call *ast.CallExpr) {
	if tv, ok := c.info.Types[call.Fun]; ok && tv.IsType() {
		if len(call.Args) == 1 {
			c.checkExplicitConversion(call, tv.Type)
		}

		return
	}

	// For built-in functions such as append, go/types records a signature
	// specific to the call site, so they need no special handling.
	sig, ok := c.info.TypeOf(call.Fun).(*types.Signature)
	if !ok {
		return
	}

	params := sig.Params()
	paramType := func(i int, ellipsis bool) types.Type {
		index := i
		if sig.Variadic() && i >= params.Len()-1 {
			index = params.Len() - 1
		}

		if index < 0 || index >= params.Len() {
			return nil
		}

		t := params.At(index).Type()
		if sig.Variadic() && index == params.Len()-1 && !ellipsis {
			if sl, ok := t.(*types.Slice); ok {
				t = sl.Elem()
			}
		}

		return t
	}

	builtin := builtinOf(c.info, call.Fun)

	if len(call.Args) == 1 && builtin == nil {
		if tuple, ok := c.info.TypeOf(call.Args[0]).(*types.Tuple); ok {
			targets := make([]types.Type, tuple.Len())
			for i := range targets {
				targets[i] = paramType(i, false)
			}

			c.checkTupleConversion(call.Args[0], targets)

			return
		}
	}

	for i, arg := range call.Args {
		t := paramType(i, call.Ellipsis.IsValid())
		if t == nil {
			continue
		}

		if builtinCopiesElements(builtin, call, i) {
			c.checkUntypedConversion(arg, t, ruleConstruction)
		} else {
			c.checkImplicitConversion(arg, t, ruleConstruction)
		}
	}
}

func (c checker) walkVarDecl(d *ast.GenDecl) {
	for _, spec := range d.Specs {
		v := spec.(*ast.ValueSpec)

		targets := make([]types.Type, len(v.Names))
		for i, name := range v.Names {
			targets[i] = c.info.TypeOf(name)
		}

		c.walkAssignedValues(v.Values, targets)
	}
}

// walkConstDecl reports the constants of a protected type that d declares
// outside the file of the type without a conversion. walkNode checks the
// conversions.
func (c checker) walkConstDecl(d *ast.GenDecl) {
	for _, spec := range d.Specs {
		v := spec.(*ast.ValueSpec)

		for i, name := range v.Names {
			t := c.info.TypeOf(name)

			p := c.protects.lookup(t)
			if p == nil || p.file == c.file || i < len(v.Values) && directConversionTo(c.info, v.Values[i], t) {
				continue
			}

			c.issue(name.Pos(), ruleConstruction, fmt.Sprintf("protected constant %s declared outside its type file", name.Name))
		}
	}
}

func (c checker) walkComposite(lit *ast.CompositeLit) {
	t := c.info.TypeOf(lit)
	if t == nil {
		return
	}

	// go/types records *T for a literal whose &T is elided, as in []*T{{...}}.
	if ptr, ok := t.Underlying().(*types.Pointer); ok {
		t = ptr.Elem()
	}

	// An empty literal holds no elements, like the zero value or make.
	if len(lit.Elts) > 0 {
		pos := lit.Lbrace
		if lit.Type != nil {
			pos = lit.Type.Pos()
		}

		c.checkCrossings(pos, "direct", c.crossings(permissionConstruct, t))
	}

	switch u := t.Underlying().(type) {
	case *types.Slice:
		c.walkElements(lit.Elts, u.Elem())
	case *types.Array:
		c.walkElements(lit.Elts, u.Elem())
	case *types.Map:
		for _, elt := range lit.Elts {
			if kv, ok := elt.(*ast.KeyValueExpr); ok {
				c.checkImplicitConversion(kv.Key, u.Key(), ruleConstruction)
				c.checkImplicitConversion(kv.Value, u.Elem(), ruleConstruction)
			}
		}
	case *types.Struct:
		for i, elt := range lit.Elts {
			if kv, ok := elt.(*ast.KeyValueExpr); ok {
				// go/types records struct literal keys as uses of the field.
				if id, ok := kv.Key.(*ast.Ident); ok {
					if field, ok := c.info.Uses[id].(*types.Var); ok {
						c.checkImplicitConversion(kv.Value, field.Type(), ruleConstruction)
					}
				}
			} else if i < u.NumFields() {
				c.checkImplicitConversion(elt, u.Field(i).Type(), ruleConstruction)
			}
		}
	}
}

// walkElements checks slice or array literal elements, which may be keyed by index.
func (c checker) walkElements(elts []ast.Expr, elem types.Type) {
	for _, elt := range elts {
		if kv, ok := elt.(*ast.KeyValueExpr); ok {
			elt = kv.Value
		}

		c.checkImplicitConversion(elt, elem, ruleConstruction)
	}
}
