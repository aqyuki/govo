package analyzer

import (
	"fmt"
	"go/token"
	"go/types"
)

// crossing is a step of a conversion over the boundary of a protected type,
// which constructs a value of the type or extracts its representation.
//
//declscope:shared // conversion.go lists the crossings of each conversion
type crossing struct {
	//declscope:private
	p *protectedType
	// t is p as the conversion names it, which may be an instance of p.
	//
	//declscope:private
	t types.Type
	// needs is permissionConstruct or permissionExtract.
	//
	//declscope:private
	needs permission
}

// crossings returns a crossing that needs needs for each protected type in
// ts, in order.
//
//declscope:shared // conversion.go and walk.go build crossings with it
func (c checker) crossings(needs permission, ts ...types.Type) []crossing {
	var crossings []crossing

	for _, t := range ts {
		if p := c.protects.lookup(t); p != nil {
			crossings = append(crossings, crossing{p: p, t: t, needs: needs})
		}
	}

	return crossings
}

// checkCrossings reports the first of crossings that the code being checked
// has no permission for, so a conversion has at most one diagnostic. kind
// says how the conversion is written: direct or implicit.
//
//declscope:shared // conversion.go and walk.go check conversions with it
func (c checker) checkCrossings(pos token.Pos, kind string, crossings []crossing) {
	denied, ok := c.deniedCrossing(crossings)
	if !ok {
		return
	}

	if denied.needs == permissionConstruct {
		c.issue(pos, ruleConstruction, fmt.Sprintf("%s construction of protected type %s; use a //govo:%s function", kind, typeString(denied.t), directiveFactory))
	} else {
		c.issue(pos, ruleExtraction, fmt.Sprintf("%s extraction from protected type %s; use a //govo:%s function", kind, typeString(denied.t), directiveConverter))
	}
}

// deniedCrossing returns the first of crossings that the code being checked
// has no permission for, if any.
func (c checker) deniedCrossing(crossings []crossing) (crossing, bool) {
	for _, x := range crossings {
		if !c.permission(x.p).includes(x.needs) {
			return x, true
		}
	}

	return crossing{}, false
}
