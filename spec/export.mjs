// Writes the cases of cases.qnt to internal/analyzer/testdata/model, one case
// per line in a stable order.
import { execFileSync } from "node:child_process";
import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

const outputDir = join(import.meta.dirname, "../internal/analyzer/testdata/model");

// plain converts a value of the ITF trace format to ordinary JSON. Sets are
// sorted, since Quint does not specify their order. Maps have string keys.
function plain(value) {
  if (Array.isArray(value)) return value.map(plain);
  if (typeof value !== "object" || value === null) return value;
  if ("#bigint" in value) return Number(value["#bigint"]);
  if ("#tup" in value) return value["#tup"].map(plain);
  if ("#set" in value) return sorted(value["#set"].map(plain));
  if ("#map" in value) return Object.fromEntries(sorted(value["#map"].map(plain)));
  return Object.fromEntries(
    Object.keys(value)
      .sort()
      .map((key) => [key, plain(value[key])]),
  );
}

function sorted(values) {
  return values
    .map((value) => [JSON.stringify(value), value])
    .sort(([a], [b]) => (a < b ? -1 : a > b ? 1 : 0))
    .map(([, value]) => value);
}

const workDir = mkdtempSync(join(tmpdir(), "govo-model-"));

try {
  const trace = join(workDir, "cases.itf.json");
  execFileSync(
    "quint",
    ["run", join(import.meta.dirname, "cases.qnt"), "--max-samples=1", "--max-steps=1", "--verbosity=0", `--out-itf=${trace}`],
    { stdio: "inherit" },
  );

  const [{ "#meta": _, ...tables }] = JSON.parse(readFileSync(trace, "utf8")).states;

  mkdirSync(outputDir, { recursive: true });
  for (const [name, cases] of Object.entries(tables)) {
    const lines = plain(cases).map((item) => JSON.stringify(item));
    writeFileSync(join(outputDir, `${name}.json`), `[\n${lines.join(",\n")}\n]\n`);
    console.log(`${name}: ${lines.length} cases`);
  }
} finally {
  rmSync(workDir, { recursive: true });
}
