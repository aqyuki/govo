package analyzer

// permission is a set of the direct uses that code may make of a protected
// type. A function has the union of what its directives grant.
//
//declscope:shared // directive.go grants it and the checks require it
type permission uint8

//declscope:shared // directive.go grants them and the checks require them
const (
	permissionConstruct permission = 1 << iota
	permissionExtract
	permissionScale
	// permissionConstructUntyped is the use of an untyped value as a value
	// of the type. No directive grants it.
	permissionConstructUntyped
)

// includes reports whether p holds every use in needed.
//
//declscope:shared // directive.go and the checks test permissions with it
func (p permission) includes(needed permission) bool {
	return p&needed == needed
}

// permissionGrant holds the permission that a function has for each
// protected type. A type that it does not hold may not be used directly, so
// the nil grant permits nothing.
//
//declscope:shared // directive.go builds it and the checker holds it
type permissionGrant map[*protectedType]permission
