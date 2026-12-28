package analyzer

// permission is a set of the direct uses that code may make of a protected
// type. A function has the union of what its directives grant.
//
//declscope:shared // marker.go grants it and the checks require it
type permission uint8

//declscope:shared // marker.go grants them and the checks require them
const (
	permissionConstruct permission = 1 << iota
	permissionExtract
	permissionScale
	// permissionConstructUntyped is the use of an untyped value as a value
	// of the type. No directive grants it.
	permissionConstructUntyped
)

//declscope:shared // marker.go and the checks test permissions with it
func (p permission) includes(needed permission) bool {
	return p&needed == needed
}

// permissionGrant holds the permission that a function has for each
// protected type. A type that it does not hold may not be used directly, so
// the nil grant permits nothing.
//
//declscope:shared // marker.go builds it and the checker holds it
type permissionGrant map[*protectedType]permission

// permission returns what the code being checked may do with p directly:
// what the directives of its function grant, and every way of construction in
// a const declaration in the file that declares p.
//
//declscope:shared // the checks consult it
func (c checker) permission(p *protectedType) permission {
	granted := c.granted[p]
	if c.inConst && p.file == c.file {
		granted |= permissionConstruct | permissionConstructUntyped | permissionScale
	}

	return granted
}
