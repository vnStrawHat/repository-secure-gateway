// The licence texts of the packages the web UI is built from, for
// scripts/notices.sh (spec 072). Run in web/. Printed: the packages under
// "dependencies" and everything they need, then the build tools whose output
// is part of the bundle. A package without a licence file fails it.
const fs = require("fs");
const path = require("path");

const buildTools = ["tailwindcss", "vite"]; // the base styles; the module loader
const rule = "-".repeat(78);
const found = new Map();

function find(name, from) {
  for (let dir = from; ; dir = path.dirname(dir)) {
    const p = path.join(dir, "node_modules", name);
    if (fs.existsSync(path.join(p, "package.json"))) return fs.realpathSync(p);
    if (path.dirname(dir) === dir) return null;
  }
}

function add(name, from, optional, deep) {
  const dir = find(name, from);
  if (!dir) {
    if (optional) return;
    throw new Error(`${name} is not installed: run scripts/build-ui.sh`);
  }
  const pkg = JSON.parse(fs.readFileSync(path.join(dir, "package.json"), "utf8"));
  const key = `${pkg.name} ${pkg.version}`;
  if (found.has(key)) return;
  const files = fs.readdirSync(dir).filter((f) => /^(licen[sc]e|copying|notice)/i.test(f)).sort();
  if (!files.some((f) => !/^notice/i.test(f))) throw new Error(`${key} has no licence file`);
  found.set(key, { dir, files, license: pkg.license });
  if (!deep) return;
  for (const dep of Object.keys(pkg.dependencies ?? {})) add(dep, dir, false, true);
  for (const dep of Object.keys(pkg.peerDependencies ?? {})) add(dep, dir, pkg.peerDependenciesMeta?.[dep]?.optional, true);
}

try {
  const root = process.cwd();
  const own = JSON.parse(fs.readFileSync("package.json", "utf8"));
  for (const dep of Object.keys(own.dependencies)) add(dep, root, false, true);
  for (const tool of buildTools) add(tool, root, false, false);
} catch (err) {
  console.error(`notices: ${err.message}`);
  process.exit(1);
}

for (const key of [...found.keys()].sort()) {
  const { dir, files, license } = found.get(key);
  for (const file of files) {
    const text = fs.readFileSync(path.join(dir, file), "utf8").replace(/\r/g, "").trimEnd();
    console.log(`${rule}\n${key}, ${license} (${file})\n${rule}\n\n${text}\n`);
  }
}
