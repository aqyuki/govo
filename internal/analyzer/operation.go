package analyzer

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
)

// checkBinaryOperation checks the operands of b against the protected type
// of the other operand.
//
//declscope:shared // walk.go checks every binary expression with it
func (c checker) checkBinaryOperation(b *ast.BinaryExpr) {
	if b.Op == token.SHL || b.Op == token.SHR {
		// A shift count never takes the type of the shifted operand, and an
		// untyped constant shifted by a protected count takes its type from
		// the context, which the enclosing use site checks.
		return
	}

	// An untyped operand, as in (1 << u) + 1, has the protected type only
	// because of the context. The enclosing use site reports the whole
	// expression, so only a genuinely protected operand is checked here.
	// Only a multiplier or a divisor scales the protected operand; a
	// dividend, as in 100 / n, does not.
	x, y := c.info.TypeOf(b.X), c.info.TypeOf(b.Y)
	if c.protects.lookup(x) != nil && !untyped(c.info, b.X) {
		c.checkOperationOperand(b.Y, x, b.Op == token.MUL || b.Op == token.QUO)
	}

	if c.protects.lookup(y) != nil && !untyped(c.info, b.Y) {
		c.checkOperationOperand(b.X, y, b.Op == token.MUL)
	}
}

// checkOperationOperand checks expr, an operand of an operation with a value
// of type target. With scaling set, expr multiplies or divides that value, so
// an untyped constant is a dimensionless scalar rather than a value of the
// type, which a function with a scalar directive may use.
//
//declscope:shared // walk.go checks compound assignments with it
func (c checker) checkOperationOperand(expr ast.Expr, target types.Type, scaling bool) {
	p := c.protects.lookup(target)
	if !scaling || p == nil || !untyped(c.info, expr) || c.info.Types[expr].Value == nil {
		c.checkImplicitConversion(expr, target, ruleOperation)
		return
	}

	if !c.permission(p).includes(permissionScale) {
		c.issue(expr.Pos(), ruleOperation, fmt.Sprintf("untyped constant scales protected type %s; use a //govo:%s function", typeString(target), directiveScalar))
	}
}

// checkIncDecOperation reports x++ and x--, which add the untyped constant 1 to x.
//
//declscope:shared // walk.go checks every x++ and x-- with it
func (c checker) checkIncDecOperation(stmt *ast.IncDecStmt) {
	t := c.info.TypeOf(stmt.X)
	if c.protects.lookup(t) == nil {
		return
	}

	c.issue(stmt.TokPos, ruleOperation, fmt.Sprintf("%s applies an untyped constant to protected type %s", stmt.Tok, typeString(t)))
}

// checkSwitchOperation checks the comparisons of the tag of sw with the case
// values. The case values are converted to the type of a protected tag. Any
// other tag is converted to the types of the protected case values, and is
// reported only once.
//
//declscope:shared // walk.go checks every expression switch with it
func (c checker) checkSwitchOperation(sw *ast.SwitchStmt) {
	if sw.Tag == nil {
		return
	}

	tag := c.info.TypeOf(sw.Tag)
	protected := c.protects.lookup(tag) != nil

	var tagCrossings []crossing

	for _, stmt := range sw.Body.List {
		for _, expr := range stmt.(*ast.CaseClause).List {
			if protected {
				c.checkImplicitConversion(expr, tag, ruleOperation)
			} else {
				tagCrossings = append(tagCrossings, c.assignedConversionCrossings(tag, c.info.TypeOf(expr))...)
			}
		}
	}

	c.checkCrossings(sw.Tag.Pos(), "implicit", tagCrossings)
}
