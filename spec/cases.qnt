/// Finite sets of cases with the diagnostics that the model expects. They are
/// exported to internal/analyzer/testdata/model, where model_test.go checks
/// that govo reports the same.
module cases {
  import markers.* from "./markers"
  import conversions.* from "./conversions"
  import ignores.* from "./ignores"

  /// `want` holds the rule ID that each use receives, or "".
  type ConversionCase = { context: Context, want: Set[{ use: Use, rule: str }] }

  pure val CONVERSION_CASES: Set[ConversionCase] =
    CONTEXTS.map(context => { context: context, want: usesIn(context).map(use => { use: use, rule: diagnostic(context, use) }) })

  type MarkerInput = { fn: Func, doc: List[Directive] }

  pure def directivesNaming(types: Set[List[str]]): Set[Directive] =
    tuples(COMMANDS, types).map(((command, names)) => { command: command, types: names })

  pure def docs(types: Set[List[str]], max: int): Set[List[Directive]] =
    directivesNaming(types).allListsUpTo(max)

  /// A function that always accepts and returns U, and T as given.
  pure def pairFunc(accepts: bool, returns: bool): Func = {
    declared: Set("T", "U"),
    numeric: Set("T"),
    accepts: if (accepts) Set("T", "U") else Set("U"),
    returns: if (returns) Set("T", "U") else Set("U"),
  }

  /// The same in a file that declares only T.
  pure def singleFunc(accepts: bool, returns: bool): Func = {
    declared: Set("T"),
    numeric: Set("T"),
    accepts: if (accepts) Set("T") else Set(),
    returns: if (returns) Set("T") else Set(),
  }

  pure val MARKER_INPUTS: Set[MarkerInput] = tuples(Bool, Bool).map(((accepts, returns)) => Set(
    docs(Set(["T"], ["U"], ["T", "T"], ["T", "U"]), 2).map(doc => { fn: pairFunc(accepts, returns), doc: doc }),
    docs(Set(["T"]), 3).map(doc => { fn: pairFunc(accepts, returns), doc: doc }),
    docs(Set([]), 1).map(doc => { fn: pairFunc(accepts, returns), doc: doc }),
    docs(Set([], ["T"], ["U"]), 2).map(doc => { fn: singleFunc(accepts, returns), doc: doc }),
  ).flatten()).flatten()

  type MarkerCase = { fn: Func, doc: List[Directive], findings: Set[Finding], granted: str -> Set[str] }

  pure val MARKER_CASES: Set[MarkerCase] = MARKER_INPUTS.map(i =>
    { fn: i.fn, doc: i.doc, findings: markerFindings(i.fn, i.doc), granted: permissions(i.fn, i.doc) })

  /// An ignore directive as written, without its position.
  type Written = { rules: List[str], reason: bool }

  /// The ignore directives above a statement and at the end of its line, with
  /// the rules of the other diagnostics there.
  type IgnoreInput = { above: List[Written], trailing: List[Written], found: Set[str], strict: bool }

  /// GOVD002 cannot be suppressed, so listing it is invalid.
  pure val RULE_LISTS: Set[List[str]] = Set(
    [], ["GOV001"], ["GOV002"], ["GOVD001"], ["GOVD002"], ["GOVD003"], ["GOVD004"],
    ["GOV001", "GOV001"], ["GOV001", "GOV002"], ["GOVD002", "GOV001"],
  )

  pure def written(lists: Set[List[str]], reasons: Set[bool]): Set[Written] =
    tuples(lists, reasons).map(((rules, reason)) => { rules: rules, reason: reason })

  pure val IGNORE_INPUTS: Set[IgnoreInput] = Set(
    // Every pair of directives above each kind of diagnostic
    tuples(written(RULE_LISTS, Set(true)).allListsUpTo(2), Set(Set(), Set("GOV001"), Set("GOV001", "GOV002"), Set("GOVD001"), Set("GOVD004")))
      .map(((above, found)) => { above: above, trailing: [], found: found, strict: false }),
    // Three directives, where precedence and repetition meet
    tuples(written(Set([], ["GOV001"], ["GOV002"], ["GOV001", "GOV002"]), Set(true)).allListsUpTo(3), Set(Set("GOV001"), Set("GOV002")))
      .map(((above, found)) => { above: above, trailing: [], found: found, strict: false }),
    // Missing reasons, which an ignore directive above can suppress
    tuples(written(RULE_LISTS, Bool).allListsUpTo(2), Set(Set(), Set("GOV001")))
      .map(((above, found)) => { above: above, trailing: [], found: found, strict: true }),
    // A directive at the end of the line, alone and below another one
    tuples(written(RULE_LISTS, Set(true)).allListsUpTo(1), written(RULE_LISTS, Set(true)), Set(Set("GOV001"), Set("GOV001", "GOV002")))
      .map(((above, trailing, found)) => { above: above, trailing: [trailing], found: found, strict: false }),
    tuples(written(RULE_LISTS, Set(true)).allListsUpTo(1), written(RULE_LISTS, Set(false)))
      .map(((above, trailing)) => { above: above, trailing: [trailing], found: Set("GOV001"), strict: true }),
  ).flatten()

  /// Positions are the source order: the directives above, the other
  /// directives, the statement, and the trailing directive.
  pure def siteFrom(input: IgnoreInput): Site = {
    pure val directivePos = input.above.length()
    pure val statementPos = directivePos + 1
    {
      ignores: range(0, input.above.length()).foldl([], (acc, i) =>
        acc.append({ pos: i, trailing: false, rules: input.above[i].rules, reason: input.above[i].reason })
      ).concat(input.trailing.foldl([], (acc, w) =>
        acc.append({ pos: statementPos + 1, trailing: true, rules: w.rules, reason: w.reason }))),
      target: statementPos,
      found: input.found.map(rule =>
        { pos: if (rule.in(Set("GOVD001", "GOVD004"))) directivePos else statementPos, rule: rule, about: "" }),
      strict: input.strict,
    }
  }

  type IgnoreCase = { above: List[Written], trailing: List[Written], found: Set[str], strict: bool, want: Set[Issue] }

  pure val IGNORE_CASES: Set[IgnoreCase] = IGNORE_INPUTS.map(i =>
    { above: i.above, trailing: i.trailing, found: i.found, strict: i.strict, want: report(siteFrom(i)) })

  var conversions: Set[ConversionCase]
  var markers: Set[MarkerCase]
  var ignores: Set[IgnoreCase]

  action init = all {
    conversions' = CONVERSION_CASES,
    markers' = MARKER_CASES,
    ignores' = IGNORE_CASES,
  }

  action step = all {
    conversions' = conversions,
    markers' = markers,
    ignores' = ignores,
  }
}
