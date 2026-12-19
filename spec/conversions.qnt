/// The diagnostic that a conversion or an operation involving the protected
/// types T and U receives, by where it is written.
/// Sections "Trusted boundary" and "Detected operations" of docs/spec.md.
module conversions {
  import markers.* from "./markers"

  pure val PROTECTED = Set("T", "U")

  /// Where code is written. `granted` is what the markers of the enclosing
  /// function permit for each protected type.
  type Context = {
    // Whether the code is in the file that declares the protected types.
    declaring: bool,
    // "func", "var" for a package-level variable, or "const".
    decl: str,
    granted: str -> Set[str],
  }

  /// An operand or a target of a conversion is a protected type, "raw" for
  /// another concrete type, "interface", or "untyped" for an untyped constant.
  type Use =
    // target(source)
    | Convert({ source: str, target: str })
    // (*target)(&source), which shares the storage of its operand
    | Alias({ source: str, target: str })
    // A value of an unnamed collection type used as T, or the reverse
    | Assign({ source: str, target: str })
    // An untyped constant, or an untyped non-constant expression, used as T
    | Implicit(str)
    // An operation between a T and an untyped operand. `how` is "scale" for
    // the multiplier in * or the divisor in /, and "value" otherwise.
    | Operate({ how: str, operand: str })

  /// "A `const` declaration in the type declaration file may construct the
  /// protected type explicitly or implicitly, whatever the type of the
  /// declared constant, and needs no marker."
  pure def constConstructs(context: Context): bool =
    context.decl == "const" and context.declaring

  pure def mayConstruct(context: Context, t: str): bool =
    constConstructs(context) or CONSTRUCT.in(context.granted.get(t))

  /// "Extraction is not permitted" in a `const` declaration.
  pure def mayExtract(context: Context, t: str): bool =
    EXTRACT.in(context.granted.get(t))

  /// "If both violate the rules, only `GOV001` is reported."
  pure def directDiagnostic(context: Context, constructs: Set[str], extracts: Set[str]): str =
    if (constructs.exists(t => not(mayConstruct(context, t)))) "GOV001"
    else if (extracts.exists(t => not(mayExtract(context, t)))) "GOV002"
    else ""

  pure def convertDiagnostic(context: Context, source: str, target: str): str =
    // A conversion from the same protected type does not cross the type
    // boundary, and conversions to interfaces are not extraction.
    if (source == target or target == "interface") ""
    else directDiagnostic(context, Set(target).intersect(PROTECTED), Set(source).intersect(PROTECTED))

  /// Such a conversion needs both permissions "of every protected type whose
  /// storage it shares, whether as the base type before or after".
  pure def aliasDiagnostic(context: Context, source: str, target: str): str = {
    pure val involved = Set(source, target).intersect(PROTECTED)
    if (source == target) "" else directDiagnostic(context, involved, involved)
  }

  /// An untyped operand is reported "even in the marked functions", except in
  /// `const` declarations and for the constants that a `scalar` function
  /// scales by. "Only untyped constants are scalars."
  pure def operateDiagnostic(context: Context, how: str, operand: str): str =
    if (constConstructs(context)) ""
    else if (how == "scale" and operand == "constant" and SCALE.in(context.granted.get("T"))) ""
    else "GOV003"

  /// The rule ID of the only diagnostic that `use` receives, or "".
  pure def diagnostic(context: Context, use: Use): str =
    match use {
      | Convert(c) => convertDiagnostic(context, c.source, c.target)
      | Alias(a) => aliasDiagnostic(context, a.source, a.target)
      | Assign(a) => convertDiagnostic(context, a.source, a.target)
      | Implicit(_) => if (constConstructs(context)) "" else "GOV001"
      | Operate(o) => operateDiagnostic(context, o.how, o.operand)
    }

  pure val USES: Set[Use] = Set(
    tuples(Set("T", "U", "raw", "untyped"), Set("T", "U", "raw", "interface")).map(((source, target)) => Convert({ source: source, target: target })),
    tuples(Set("T", "U", "raw"), Set("T", "U", "raw")).map(((source, target)) => Alias({ source: source, target: target })),
    Set(("raw", "T"), ("T", "raw"), ("T", "T")).map(((source, target)) => Assign({ source: source, target: target })),
    Set("constant", "expression").map(operand => Implicit(operand)),
    tuples(Set("value", "scale"), Set("constant", "expression")).map(((how, operand)) => Operate({ how: how, operand: operand })),
  ).flatten()

  /// The permissions that markers can grant for T, which is numeric, and for
  /// U. A `scalar` is valid only beside a permission to construct.
  pure val GRANTS: Set[str -> Set[str]] = tuples(
    Set(CONSTRUCT, EXTRACT, SCALE).powerset().filter(g => SCALE.in(g) implies CONSTRUCT.in(g)),
    Set(CONSTRUCT, EXTRACT).powerset(),
  ).map(((t, u)) => Map("T" -> t, "U" -> u))

  pure val NOTHING_GRANTED = Map("T" -> Set(), "U" -> Set())

  /// Markers are valid only on functions in the declaration file.
  pure val CONTEXTS: Set[Context] =
    GRANTS.map(g => { declaring: true, decl: "func", granted: g })
      .union(Set("var", "const").map(d => { declaring: true, decl: d, granted: NOTHING_GRANTED }))
      .union(Set("func", "var", "const").map(d => { declaring: false, decl: d, granted: NOTHING_GRANTED }))

  /// Whether Go accepts `use` there: constant expressions contain no pointers,
  /// interfaces, collections, or non-constant operands.
  pure def isWritable(context: Context, use: Use): bool =
    context.decl == "const" implies match use {
      | Convert(c) => c.target != "interface"
      | Alias(_) => false
      | Assign(_) => false
      | Implicit(operand) => operand == "constant"
      | Operate(o) => o.operand == "constant"
    }

  pure def usesIn(context: Context): Set[Use] =
    USES.filter(use => isWritable(context, use))
}
