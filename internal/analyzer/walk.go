package analyzer

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"

	"golang.org/x/tools/go/ast/edge"
	"golang.org/x/tools/go/ast/inspector"
)

// walkedNodes must hold every node type that walkNode has a case for.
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
		// A | B in a constraint and M[V] for a generic map type M denote
		// types, so their operands are not values to check.
		if expr, ok := cursor.Node().(ast.Expr); ok && c.info.Types[expr].IsType() {
			return true
		}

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
			c.walkAssignedValues(n.Results, walkedVarTypes(c.signature.Results()))

		case *ast.CompositeLit:
			c.walkComposite(n)

		case *ast.SendStmt:
			if ch, ok := c.info.TypeOf(n.Chan).Underlying().(*types.Chan); ok {
				c.checkImplicitConversion(n.Value, ch.Elem(), ruleConstruction)
			}

		case *ast.IndexExpr:
			if m, ok := c.info.TypeOf(n.X).Underlying().(*types.Map); ok {
				c.checkImplicitConversion(n.Index, m.Key(), ruleConstruction)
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
	if tv := c.info.Types[call.Fun]; tv.IsType() {
		c.checkExplicitConversion(call, tv.Type)
		return
	}

	// go/types records no signature for a constant call of a built-in
	// function, such as min(One, 2). The type that it records for an untyped
	// argument is the one that the argument takes from the others.
	if c.info.Types[call].Value != nil {
		for _, arg := range call.Args {
			c.checkUntypedConversion(arg, c.info.TypeOf(arg), ruleConstruction)
		}

		return
	}

	// For other calls of built-in functions such as append, it records a
	// signature specific to the call site.
	sig, ok := c.info.TypeOf(call.Fun).Underlying().(*types.Signature)
	if !ok {
		// Operations through a type parameter are outside the rules.
		return
	}

	if len(call.Args) == 1 {
		if tuple, ok := c.info.TypeOf(call.Args[0]).(*types.Tuple); ok {
			c.checkTupleConversion(call.Args[0], walkedArgTargets(sig, tuple.Len(), false))
			return
		}
	}

	builtin := builtinOf(c.info, call.Fun)

	targets := walkedArgTargets(sig, len(call.Args), call.Ellipsis.IsValid())
	for i, arg := range call.Args {
		if builtinCopiesElements(builtin, call, i) {
			c.checkUntypedConversion(arg, targets[i], ruleConstruction)
		} else {
			c.checkImplicitConversion(arg, targets[i], ruleConstruction)
		}
	}
}

// walkedArgTargets returns the types that the n values passed to a function
// with signature sig are assigned to. spread is set if the last one is the
// variadic slice itself, as in f(s...).
func walkedArgTargets(sig *types.Signature, n int, spread bool) []types.Type {
	targets := walkedVarTypes(sig.Params())
	if !sig.Variadic() || spread {
		return targets
	}

	last := len(targets) - 1
	elem := targets[last].(*types.Slice).Elem()

	targets = targets[:last]
	for len(targets) < n {
		targets = append(targets, elem)
	}

	return targets
}

func walkedVarTypes(vars *types.Tuple) []types.Type {
	targets := make([]types.Type, 0, vars.Len())
	for v := range vars.Variables() {
		targets = append(targets, v.Type())
	}

	return targets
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
			kv := elt.(*ast.KeyValueExpr)
			c.checkImplicitConversion(kv.Key, u.Key(), ruleConstruction)
			c.checkImplicitConversion(kv.Value, u.Elem(), ruleConstruction)
		}
	case *types.Struct:
		for i, elt := range lit.Elts {
			if kv, ok := elt.(*ast.KeyValueExpr); ok {
				// go/types records the key as a use of the field.
				c.checkImplicitConversion(kv.Value, c.info.TypeOf(kv.Key), ruleConstruction)
			} else {
				c.checkImplicitConversion(elt, u.Field(i).Type(), ruleConstruction)
			}
		}
	}
}

// walkElements checks slice or array literal elements, which may be keyed by
// index.
func (c checker) walkElements(elts []ast.Expr, elem types.Type) {
	for _, elt := range elts {
		if kv, ok := elt.(*ast.KeyValueExpr); ok {
			elt = kv.Value
		}

		c.checkImplicitConversion(elt, elem, ruleConstruction)
	}
}
