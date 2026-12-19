/// Properties that hold for every exported case, and the examples that
/// docs/spec.md gives.
module casesTest {
  import markers.* from "./markers"
  import conversions.* from "./conversions"
  import ignores.* from "./ignores"
  import cases.* from "./cases"

  pure def reorder(doc: List[a], order: List[int]): List[a] =
    order.foldl([], (acc, i) => acc.append(doc[i]))

  pure def orders(count: int): Set[List[int]] =
    0.to(count - 1).allListsUpTo(count).filter(order =>
      order.length() == count and order.indices().map(i => order[i]).size() == count)

  pure val REORDERINGS = 0.to(3).mapBy(count => if (count == 0) Set([]) else orders(count))

  /// The directives of a function may appear in any order.
  run markerOrderTest = all {
    assert(MARKER_INPUTS.forall(i =>
      REORDERINGS.get(i.doc.length()).forall(order =>
        permissions(i.fn, reorder(i.doc, order)) == permissions(i.fn, i.doc)))),
    init,
  }

  /// Removing everything that GOVD004 reports leaves the permissions as they
  /// are.
  run redundantMarkerTest = all {
    assert(MARKER_INPUTS.forall(i => {
      pure val valid = validMarks(i.fn, i.doc)
      pure val needed = valid.exclude(redundantMarks(i.fn, i.doc))
      i.fn.declared.forall(name => permissionsOf(needed, name) == permissionsOf(valid, name))
    })),
    init,
  }

  /// An invalid type in a directive does not affect the others.
  run independentTypesTest = all {
    assert(MARKER_INPUTS.forall(i => i.fn.declared.forall(name => {
      pure val alone = i.doc.foldl([], (acc, directive) => acc.append({
        command: directive.command,
        types: namedTypes(i.fn, directive).select(t => t == name),
      })).select(directive => directive.types != [])
      permissions(i.fn, alone).get(name) == permissions(i.fn, i.doc).get(name)
    }))),
    init,
  }

  /// `op` is a `factory` and a `converter` together.
  run opEquivalenceTest = all {
    assert(Set("factory", "converter").map(command => grantedBy(command)).flatten() == grantedBy("op")),
    init,
  }

  /// More permission never adds a diagnostic.
  run monotonicPermissionsTest = all {
    assert(GRANTS.forall(less => GRANTS.forall(more =>
      PROTECTED.forall(t => less.get(t).subseteq(more.get(t))) implies USES.forall(use => {
        pure def diagnosticWith(granted) = diagnostic({ declaring: true, decl: "func", granted: granted }, use)
        diagnosticWith(less) == "" implies diagnosticWith(more) == ""
      })))),
    init,
  }

  /// Construction takes priority: extraction is reported only where every
  /// construction that the conversion needs is permitted.
  run constructionPriorityTest = all {
    assert(CONTEXTS.forall(context => usesIn(context).forall(use =>
      diagnostic(context, use) == "GOV002" implies match use {
        | Convert(c) => c.target.in(PROTECTED) implies mayConstruct(context, c.target)
        | Alias(a) => Set(a.source, a.target).intersect(PROTECTED).forall(t => mayConstruct(context, t))
        | Assign(a) => a.target == "raw"
        | Implicit(_) => false
        | Operate(_) => false
      }))),
    init,
  }

  /// Outside the declaration file no use of a protected type is permitted.
  run otherFilesTest = all {
    assert(CONTEXTS.filter(context => not(context.declaring)).forall(context => and {
      diagnostic(context, Convert({ source: "raw", target: "T" })) == "GOV001",
      diagnostic(context, Convert({ source: "T", target: "raw" })) == "GOV002",
      diagnostic(context, Implicit("constant")) == "GOV001",
      diagnostic(context, Operate({ how: "scale", operand: "constant" })) == "GOV003",
    })),
    init,
  }

  pure def reportedFound(site: Site): Set[Issue] = site.found.intersect(report(site))

  pure def withoutRule(site: Site, pos: int, rule: str): Site = {
    pure val kept = site.ignores.foldl([], (acc, ignore) =>
      if (ignore.pos != pos) acc.append(ignore)
      else {
        pure val rules = ignore.rules.select(id => id != rule)
        if (rules == []) acc else acc.append(ignore.with("rules", rules))
      })
    site.with("ignores", kept)
  }

  /// Removing an unused directive or rule ID exposes no other diagnostic.
  run unusedIgnoreTest = all {
    assert(IGNORE_INPUTS.forall(i => {
      pure val site = siteFrom(i)
      report(site).filter(issue => issue.rule == "GOVD002").forall(issue => {
        pure val fixed = if (issue.about == "") site.with("ignores", site.ignores.select(ignore => ignore.pos != issue.pos))
          else withoutRule(site, issue.pos, issue.about)
        reportedFound(fixed) == reportedFound(site)
      })
    })),
    init,
  }

  /// A rule ID is never both unused and redundant in one directive.
  run unusedOrRedundantTest = all {
    assert(IGNORE_INPUTS.forall(i => {
      pure val reported = report(siteFrom(i))
      reported.filter(issue => issue.rule == "GOVD002").forall(issue =>
        not(issue.with("rule", "GOVD004").in(reported)))
    })),
    init,
  }

  /// An ignore directive without a valid rule ID affects nothing: the report
  /// differs from that without the directive only in the diagnostics about it.
  run inactiveIgnoreTest = all {
    assert(IGNORE_INPUTS.forall(i => {
      pure val site = siteFrom(i)
      site.ignores.indices().map(index => site.ignores[index]).filter(ignore => not(isActive(ignore))).forall(inactive => {
        pure val others = site.with("ignores", site.ignores.select(ignore => ignore.pos != inactive.pos))
        pure val unrelated = report(site).filter(issue => issue.pos != inactive.pos)
        // Another directive may be used only by the invalid rule ID.
        report(others).filter(issue => issue.rule != "GOVD002") == unrelated.filter(issue => issue.rule != "GOVD002")
      })
    })),
    init,
  }

  /// A trailing directive never suppresses the diagnostic about its own
  /// missing reason.
  run ownMissingReasonTest = all {
    assert(IGNORE_INPUTS.filter(i => i.strict and i.above == []).forall(i =>
      activeIgnores(siteFrom(i)).forall(ignore =>
        ignore.reason or { pos: ignore.pos, rule: "GOVD003", about: "" }.in(report(siteFrom(i)))))),
    init,
  }

  pure def reportFor(above: List[List[str]], found: Set[str]): Set[Issue] =
    report(siteFrom({
      above: above.foldl([], (acc, rules) => acc.append({ rules: rules, reason: true })),
      trailing: [],
      found: found,
      strict: false,
    }))

  /// Listed rule IDs take precedence over a directive that targets all rules,
  /// wherever it appears, and different rule IDs are not redundant.
  run ignorePrecedenceTest = all {
    assert(reportFor([[], ["GOV001"]], Set("GOV001")) == Set({ pos: 0, rule: "GOVD004", about: "" })),
    assert(reportFor([["GOV001"], []], Set("GOV001")) == Set({ pos: 1, rule: "GOVD004", about: "" })),
    assert(reportFor([[], []], Set("GOV001")) == Set({ pos: 1, rule: "GOVD004", about: "" })),
    assert(reportFor([["GOV001"], ["GOV002"]], Set("GOV001", "GOV002")) == Set()),
    assert(reportFor([["GOV001", "GOV002"]], Set("GOV001")) == Set({ pos: 0, rule: "GOVD002", about: "GOV002" })),
    init,
  }
}
