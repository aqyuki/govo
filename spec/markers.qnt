/// The permissions that the factory, converter, op, and scalar directives of
/// one function grant, and the diagnostics about those directives.
/// Section "Directives" of docs/spec.md.
module markers {
  pure val CONSTRUCT = "construct"
  pure val EXTRACT = "extract"
  pure val SCALE = "scale"

  pure val COMMANDS = Set("factory", "converter", "op", "scalar")

  /// A directive line. `types` holds the names as written; it is empty when
  /// the directive omits them.
  type Directive = { command: str, types: List[str] }

  /// What the directives of a function are judged against.
  type Func = {
    // The protected types declared in the file of the function.
    declared: Set[str],
    // Those of them with a numeric underlying type.
    numeric: Set[str],
    // Those that the receiver or an argument has, directly or by pointer.
    accepts: Set[str],
    // Those that a return value has.
    returns: Set[str],
  }

  /// A type that a directive names: `line` and `index` locate it in the doc
  /// comment. `name` is "" when the directive omits the name and the file
  /// does not declare exactly one protected type.
  type Mark = { line: int, index: int, command: str, name: str }

  /// A diagnostic about the directive at `line`, concerning the type `about`.
  type Finding = { line: int, rule: str, about: str }

  /// A `factory` may construct the type, a `converter` may extract its
  /// underlying representation, and an `op` may do both.
  pure def grantedBy(command: str): Set[str] =
    if (command == "factory") Set(CONSTRUCT)
    else if (command == "converter") Set(EXTRACT)
    else if (command == "op") Set(CONSTRUCT, EXTRACT)
    else Set(SCALE)

  /// "The type name may be omitted if the file declares only one protected
  /// type; it is required if the file declares more than one."
  pure def namedTypes(fn: Func, directive: Directive): List[str] =
    if (directive.types != []) directive.types
    else if (fn.declared.size() == 1) [fn.declared.getOnlyElement()]
    else [""]

  /// Other directives in the doc comment, such as `ignore`, name no types.
  pure def marks(fn: Func, doc: List[Directive]): Set[Mark] =
    doc.indices().filter(line => doc[line].command.in(COMMANDS)).map(line => {
      pure val names = namedTypes(fn, doc[line])
      names.indices().map(index => { line: line, index: index, command: doc[line].command, name: names[index] })
    }).flatten()

  /// "A return signature such as `(Code, error)` is valid" for a factory, "the
  /// receiver or an argument has that protected type" for a converter, and an
  /// op "must pass both checks".
  pure def fitsShape(fn: Func, mark: Mark): bool = and {
    mark.name.in(fn.declared),
    CONSTRUCT.in(grantedBy(mark.command)) implies mark.name.in(fn.returns),
    EXTRACT.in(grantedBy(mark.command)) implies mark.name.in(fn.accepts),
  }

  /// "Each type named in a `scalar` directive must have a numeric underlying
  /// type, and the function must be a `factory` or `op` of that type with a
  /// valid marker." The other markers may appear in any order.
  pure def isValid(fn: Func, written: Set[Mark], mark: Mark): bool = and {
    fitsShape(fn, mark),
    mark.command == "scalar" implies and {
      mark.name.in(fn.numeric),
      written.exists(m => m.name == mark.name and CONSTRUCT.in(grantedBy(m.command)) and fitsShape(fn, m)),
    },
  }

  pure def validMarks(fn: Func, doc: List[Directive]): Set[Mark] = {
    pure val written = marks(fn, doc)
    written.filter(m => isValid(fn, written, m))
  }

  pure def permissionsOf(valid: Set[Mark], name: str): Set[str] =
    valid.filter(m => m.name == name).map(m => grantedBy(m.command)).flatten()

  /// What the function may do with each type directly. "A redundant directive
  /// still grants its permission."
  pure def permissions(fn: Func, doc: List[Directive]): str -> Set[str] = {
    pure val valid = validMarks(fn, doc)
    fn.declared.mapBy(name => permissionsOf(valid, name))
  }

  pure def precedes(a: Mark, b: Mark): bool =
    a.line < b.line or (a.line == b.line and a.index < b.index)

  /// A type named by two valid directives of the same command is redundant in
  /// the later one. One that a valid `op` names is redundant in a `factory` or
  /// `converter`, wherever it appears.
  pure def isRedundant(valid: Set[Mark], mark: Mark): bool =
    valid.exists(other => other.name == mark.name and or {
      other.command == mark.command and precedes(other, mark),
      other.command == "op" and mark.command.in(Set("factory", "converter")),
    })

  pure def redundantMarks(fn: Func, doc: List[Directive]): Set[Mark] = {
    pure val valid = validMarks(fn, doc)
    valid.filter(m => isRedundant(valid, m))
  }

  pure def finding(rule: str, mark: Mark): Finding =
    { line: mark.line, rule: rule, about: mark.name }

  pure def markerFindings(fn: Func, doc: List[Directive]): Set[Finding] = {
    pure val invalid = marks(fn, doc).exclude(validMarks(fn, doc))
    invalid.map(m => finding("GOVD001", m)).union(redundantMarks(fn, doc).map(m => finding("GOVD004", m)))
  }
}
