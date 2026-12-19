/// The doc comment of one function while a developer edits its directives
/// line by line. It combines the markers with the ignore directives, which can
/// suppress the diagnostics about the lines after them.
module annotations {
  import markers.* from "./markers"
  import ignores.* from "./ignores"

  /// A line holds a marker, or an ignore directive, whose `reason` says
  /// whether it has one.
  type Line =
    | Marker(Directive)
    | Suppression({ rules: List[str], reason: bool })

  pure val MAX_LINES = 6

  pure val LINES: Set[Line] = Set(
    tuples(COMMANDS, Set(["T"], ["U"], ["T", "U"])).map(((command, types)) => Marker({ command: command, types: types })),
    tuples(Set([], ["GOVD001"], ["GOVD003"], ["GOVD004"], ["GOVD001", "GOVD004"], ["GOV999"]), Bool)
      .map(((rules, reason)) => Suppression({ rules: rules, reason: reason })),
  ).flatten()

  /// The type T is numeric, and U is not.
  pure val FUNCS: Set[Func] = tuples(Set("T", "U").powerset(), Set("T", "U").powerset()).map(((accepts, returns)) =>
    { declared: Set("T", "U"), numeric: Set("T"), accepts: accepts, returns: returns })

  pure def directiveOf(line: Line): Directive =
    match line {
      | Marker(directive) => directive
      | Suppression(s) => { command: "ignore", types: s.rules }
    }

  pure def directives(lines: List[Line]): List[Directive] =
    lines.foldl([], (acc, line) => acc.append(directiveOf(line)))

  pure def ignoreAt(line: Line, pos: int): List[Ignore] =
    match line {
      | Marker(_) => []
      | Suppression(s) => [{ pos: pos, trailing: false, rules: s.rules, reason: s.reason }]
    }

  pure def siteOf(func: Func, lines: List[Line], strictReason: bool): Site = {
    ignores: range(0, lines.length()).foldl([], (acc, i) => acc.concat(ignoreAt(lines[i], i))),
    target: lines.length(),
    found: markerFindings(func, directives(lines)).map(f => { pos: f.line, rule: f.rule, about: f.about }),
    strict: strictReason,
  }

  pure def without(lines: List[Line], index: int): List[Line] =
    lines.slice(0, index).concat(lines.slice(index + 1, lines.length()))

  pure def reversed(lines: List[Line]): List[Line] =
    lines.foldl([], (acc, line) => [line].concat(acc))

  /// The function being annotated.
  var fn: Func
  /// The directives in its doc comment.
  var doc: List[Line]
  /// Whether `ignore.missing-reason` is `error`.
  var strict: bool

  val site: Site = siteOf(fn, doc, strict)
  val reported: Set[Issue] = report(site)
  val granted: str -> Set[str] = permissions(fn, directives(doc))

  action init = {
    nondet func = FUNCS.oneOf()
    nondet strictReason = Bool.oneOf()
    all {
      fn' = func,
      doc' = [],
      strict' = strictReason,
    }
  }

  action insertLine = {
    nondet line = LINES.oneOf()
    nondet index = 0.to(doc.length()).oneOf()
    all {
      doc.length() < MAX_LINES,
      doc' = doc.slice(0, index).append(line).concat(doc.slice(index, doc.length())),
      fn' = fn,
      strict' = strict,
    }
  }

  action deleteLine = all {
    doc.length() > 0,
    {
      nondet index = doc.indices().oneOf()
      doc' = without(doc, index)
    },
    fn' = fn,
    strict' = strict,
  }

  action step = any {
    insertLine,
    deleteLine,
  }

  /// The directives of a function may appear in any order.
  invariant orderDoesNotMatter =
    permissions(fn, directives(reversed(doc))) == granted

  /// A function gains a permission for a type only with a shape that fits it.
  invariant grantsFitTheShape = fn.declared.forall(t => and {
    Set(CONSTRUCT, SCALE).intersect(granted.get(t)) != Set() implies t.in(fn.returns),
    EXTRACT.in(granted.get(t)) implies t.in(fn.accepts),
    SCALE.in(granted.get(t)) implies t.in(fn.numeric),
  })

  /// Each marker is needed once no diagnostic concerns a marker.
  invariant cleanMarkersAreNeeded =
    site.found == Set() implies
      doc.indices().filter(i => directives(doc)[i].command != "ignore").forall(i =>
        permissions(fn, directives(without(doc, i))) != granted)

  pure def isAbout(issues: Set[Issue], pos: int, rules: Set[str]): bool =
    issues.exists(issue => issue.pos == pos and issue.rule.in(rules))

  /// The diagnostics about markers that remain after the ignore directives.
  pure def reportedMarkers(func: Func, lines: List[Line], strictReason: bool): Set[(str, str)] = {
    pure val s = siteOf(func, lines, strictReason)
    s.found.intersect(report(s)).map(issue => (issue.rule, issue.about))
  }

  /// Deleting an ignore directive that is reported as unused exposes nothing.
  invariant unusedIgnoresAreSafeToDelete =
    reported.filter(issue => issue.rule == "GOVD002" and issue.about == "").forall(issue =>
      reportedMarkers(fn, without(doc, issue.pos), strict) == reportedMarkers(fn, doc, strict))

  /// Once no ignore directive is unused or redundant, each is needed: deleting
  /// it exposes a diagnostic about another line.
  invariant cleanIgnoresAreNeeded =
    ignoreFindings(site) == Set() implies activeIgnores(site).forall(ignore => {
      val others = site.with("ignores", site.ignores.select(other => other.pos != ignore.pos))
      issues(site).exists(issue => and {
        issue.pos != ignore.pos,
        isSuppressed(site, issue),
        not(isSuppressed(others, issue)),
      })
    })

  /// The same rule of the same directive is never both unused and redundant.
  invariant neverUnusedAndRedundant =
    reported.filter(issue => issue.rule == "GOVD002").forall(issue =>
      not(issue.with("rule", "GOVD004").in(reported)))

  /// A missing reason is reported unless a directive above suppresses it.
  invariant missingReasonsAreAccounted =
    activeIgnores(site).filter(ignore => strict and not(ignore.reason)).forall(ignore =>
      isAbout(reported, ignore.pos, Set("GOVD003"))
        or activeIgnores(site).exists(above => above.pos < ignore.pos and names(above, "GOVD003")))

  /// Nothing suppresses a diagnostic that the ignore directives themselves
  /// determine.
  invariant ignoreFindingsAreReported =
    ignoreFindings(site).subseteq(reported)

  /// Reachable states that show the invariants are not vacuous.
  observation scalesWithoutDiagnostics =
    SCALE.in(granted.get("T")) and reported == Set()

  observation suppressesMissingReason =
    strict and issues(site).exists(issue => issue.rule == "GOVD003" and not(issue.in(reported)))

  observation suppressesRedundantMarker =
    site.found.exists(issue => issue.rule == "GOVD004" and not(issue.in(reported)))

  observation keepsAnIgnoreDirective =
    activeIgnores(site) != Set() and reported == Set()
}
