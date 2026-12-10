// The licence texts of what the gateway is built from, for scripts/notices.sh
// (spec 072). A module or a package without a licence file fails it.
//   go list ... | bun licenses.js go    stdin: "<module> <version>\t<module dir>\t<package dir>"
//   bun licenses.js npm                 run in web/
const fs = require("fs");
const path = require("path");

const rule = "-".repeat(78);
const isLicence = (name) => /^(licen[sc]e|unlicen[sc]e|copying|notice)([.-].*)?$/i.test(name);
const isNotice = (name) => /^notice/i.test(name);
const licences = (dir) =>
  fs.readdirSync(dir, { withFileTypes: true }).filter((e) => e.isFile() && isLicence(e.name)).map((e) => e.name).sort();
const entry = (title, file) => {
  const text = fs.readFileSync(file, "utf8").replace(/\r/g, "").trimEnd();
  console.log(`${rule}\n${title}\n${rule}\n\n${text}\n`);
};

// The licence at a module's root, and any beside the packages built or above
// them: code taken from elsewhere keeps its own in its directory.
function go() {
  const modules = new Map();
  for (const line of fs.readFileSync(0, "utf8").split(/\r?\n/).filter(Boolean)) {
    const [key, root, dir] = line.split("\t");
    if (!modules.has(key)) modules.set(key, { root, dirs: new Set([root]) });
    for (let d = dir; path.relative(root, d) !== "" && path.dirname(d) !== d; d = path.dirname(d)) modules.get(key).dirs.add(d);
  }
  if (modules.size === 0) throw new Error("go list named no module");
  for (const key of [...modules.keys()].sort()) {
    const { root, dirs } = modules.get(key);
    if (!licences(root).some((f) => !isNotice(f))) throw new Error(`${key} has no licence file`);
    for (const dir of [...dirs].sort()) {
      for (const file of licences(dir)) entry(`${key} (${path.relative(root, path.join(dir, file)).replace(/\\/g, "/")})`, path.join(dir, file));
    }
  }
}

// The packages under "dependencies" with everything they need, then the build
// tools whose output is part of the bundle.
function npm() {
  const buildTools = ["tailwindcss", "vite"]; // the base styles; the module loader
  const found = new Map();
  const find = (name, from) => {
    for (let dir = from; ; dir = path.dirname(dir)) {
      const p = path.join(dir, "node_modules", name);
      if (fs.existsSync(path.join(p, "package.json"))) return fs.realpathSync(p);
      if (path.dirname(dir) === dir) return null;
    }
  };
  const add = (name, from, optional, deep) => {
    const dir = find(name, from);
    if (!dir) {
      if (optional) return;
      throw new Error(`${name} is not installed: run scripts/build-ui.sh`);
    }
    const pkg = JSON.parse(fs.readFileSync(path.join(dir, "package.json"), "utf8"));
    const key = `${pkg.name} ${pkg.version}`;
    if (found.has(key)) return;
    const files = licences(dir);
    if (!files.some((f) => !isNotice(f))) throw new Error(`${key} has no licence file`);
    found.set(key, { dir, files, license: pkg.license });
    if (!deep) return;
    for (const dep of Object.keys(pkg.dependencies ?? {})) add(dep, dir, false, true);
    for (const dep of Object.keys(pkg.peerDependencies ?? {})) add(dep, dir, pkg.peerDependenciesMeta?.[dep]?.optional, true);
  };
  const root = process.cwd();
  const own = JSON.parse(fs.readFileSync("package.json", "utf8"));
  for (const dep of Object.keys(own.dependencies)) add(dep, root, false, true);
  for (const tool of buildTools) add(tool, root, false, false);
  for (const key of [...found.keys()].sort()) {
    const { dir, files, license } = found.get(key);
    for (const file of files) entry(`${key}, ${license} (${file})`, path.join(dir, file));
  }
}

try {
  ({ go, npm })[process.argv[2]]();
} catch (err) {
  console.error(`notices: ${err.message}`);
  process.exit(1);
}
