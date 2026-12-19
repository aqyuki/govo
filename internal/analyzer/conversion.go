package analyzer

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
)

// checkExplicitConversion checks the explicit conversion call to dest.
//
//declscope:shared // walk.go checks each conversion call with it
func (c checker) checkExplicitConversion(call *ast.CallExpr, dest types.Type) {
	arg := call.Args[0]
	source := c.info.TypeOf(arg)

	var crossings []crossing
	if from, to, ok := conversionAliases(source, dest); ok {
		crossings = c.aliasingConversionCrossings(from, to)
	} else {
		crossings = c.explicitConversionCrossings(source, dest, untyped(c.info, arg))
	}

	c.checkCrossings(ast.Unparen(call.Fun).Pos(), "direct", crossings)
}

// explicitConversionCrossings returns the crossings of an explicit
// conversion from source to dest that copies the value. go/types records
// the contextual type of an untyped operand, as in Code("ABC"), so source
// is then not a type that the conversion extracts from.
func (c checker) explicitConversionCrossings(source, dest types.Type, untypedSource bool) []crossing {
	if !untypedSource && types.Identical(source, dest) {
		return nil
	}

	crossings := c.crossings(permissionConstruct, dest)
	if untypedSource || types.IsInterface(dest) {
		return crossings
	}

	return append(crossings, c.crossings(permissionExtract, source)...)
}

// conversionAliases reports whether a conversion from source to dest yields a pointer
// that shares storage with the operand under another type: a conversion
// between pointer types, as in (*string)(&code), or from a slice to an
// array pointer, as in (*ID)(raw). It returns the types of that storage as
// seen before and after the conversion.
func conversionAliases(source, dest types.Type) (from, to types.Type, ok bool) {
	if source == nil {
		return nil, nil, false
	}

	ptr, ok := dest.Underlying().(*types.Pointer)
	if !ok {
		return nil, nil, false
	}

	switch u := source.Underlying().(type) {
	case *types.Pointer:
		return u.Elem(), ptr.Elem(), true
	case *types.Slice:
		return source, ptr.Elem(), true
	}

	return nil, nil, false
}

// aliasingConversionCrossings returns the crossings of a conversion that
// makes the storage of a value of type from accessible as type to. Reads
// and writes through the result cross the type boundary in both directions,
// so each protected type involved needs both a factory and a converter.
func (c checker) aliasingConversionCrossings(from, to types.Type) []crossing {
	if types.Identical(from, to) {
		return nil
	}

	return append(c.crossings(permissionConstruct, to, from), c.crossings(permissionExtract, to, from)...)
}

// directConversionTo reports whether expr is an explicit conversion to target.
//
//declscope:shared // walk.go accepts protected constants declared this way
func directConversionTo(info *types.Info, expr ast.Expr, target types.Type) bool {
	call, ok := ast.Unparen(expr).(*ast.CallExpr)
	if !ok {
		return false
	}

	tv, ok := info.Types[call.Fun]

	return ok && tv.IsType() && types.Identical(tv.Type, target)
}

// checkImplicitConversion checks expr where its value is implicitly converted to target.
//
//declscope:shared // walk.go and operation.go check implicitly converted values with it
func (c checker) checkImplicitConversion(expr ast.Expr, target types.Type, rule string) {
	c.checkUntypedConversion(expr, target, rule)
	c.checkAssignedConversion(expr.Pos(), c.info.TypeOf(expr), target)
}

// checkTupleConversion checks the values of a multi-valued expression, such as a
// call or a comma-ok expression, where they are assigned to targets.
//
//declscope:shared // walk.go checks multi-valued assignments, calls, and returns
func (c checker) checkTupleConversion(expr ast.Expr, targets []types.Type) {
	tuple, ok := c.info.TypeOf(expr).(*types.Tuple)
	if !ok {
		return
	}

	for i := 0; i < tuple.Len() && i < len(targets); i++ {
		c.checkAssignedConversion(expr.Pos(), tuple.At(i).Type(), targets[i])
	}
}

// checkAssignedConversion checks the implicit conversion of a value of type
// source to target.
func (c checker) checkAssignedConversion(pos token.Pos, source, target types.Type) {
	c.checkCrossings(pos, "implicit", c.assignedConversionCrossings(source, target))
}

// assignedConversionCrossings returns the crossings of the implicit
// conversion of a value of type source to target. A value of an unnamed
// array, slice, or map type is assignable to a defined type with the same
// underlying type and vice versa, so it constructs or extracts a protected
// type without a conversion.
func (c checker) assignedConversionCrossings(source, target types.Type) []crossing {
	if source == nil || target == nil || types.Identical(source, target) || !types.Identical(source.Underlying(), target.Underlying()) {
		return nil
	}

	if constructs := c.crossings(permissionConstruct, target); len(constructs) > 0 {
		return constructs
	}

	return c.crossings(permissionExtract, source)
}

// checkUntypedConversion reports expr when it is untyped and target is a
// protected type, so that its value becomes a value of that type without
// permission.
//
//declscope:shared // walk.go checks arguments that copy elements with it
func (c checker) checkUntypedConversion(expr ast.Expr, target types.Type, rule string) {
	p := c.protects.lookup(target)
	if p == nil || c.permission(p).includes(permissionConstructUntyped) || !untyped(c.info, expr) {
		return
	}

	kind := "expression"
	if c.info.Types[expr].Value != nil {
		kind = "constant"
	}

	c.issue(expr.Pos(), rule, fmt.Sprintf("untyped %s used as protected type %s", kind, typeString(target)))
}
