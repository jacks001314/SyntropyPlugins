import { spawnSync } from "node:child_process";
import { createHash } from "node:crypto";
import {
  chmodSync,
  cpSync,
  existsSync,
  mkdirSync,
  readFileSync,
  readdirSync,
  rmSync,
  statSync,
  writeFileSync,
} from "node:fs";
import { dirname, join, relative, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const dist = join(root, "dist");
const modules = ["sdk/plugin-go", "tooling/syp", "plugins/ai-teacher-board", "plugins/binance-trader"];
const targets = [
  { goos: "windows", goarch: "amd64", platform: "windows-amd64" },
  { goos: "linux", goarch: "amd64", platform: "linux-amd64" },
  { goos: "darwin", goarch: "arm64", platform: "darwin-arm64" },
];
const plugins = [
  {
    slug: "ai-teacher-board",
    command: "./cmd/ai-teacher-board",
    binary: "ai-teacher-board",
  },
  {
    slug: "binance-trader",
    command: "./cmd/binance-trader",
    binary: "binance-trader",
  },
];

function fail(message) {
  throw new Error(message);
}

function run(command, args, options = {}) {
  const result = spawnSync(command, args, {
    cwd: options.cwd ?? root,
    env: { ...process.env, ...options.env },
    encoding: "utf8",
    stdio: options.capture ? "pipe" : "inherit",
    windowsHide: true,
  });
  if (result.error) throw result.error;
  if (result.status !== 0) {
    const details = options.capture ? `\n${result.stdout ?? ""}${result.stderr ?? ""}` : "";
    fail(`${command} ${args.join(" ")} failed with exit code ${result.status}${details}`);
  }
  return (result.stdout ?? "").trim();
}

function walk(directory, suffix) {
  const result = [];
  for (const entry of readdirSync(directory, { withFileTypes: true })) {
    if (entry.name === "dist" || entry.name === ".git") continue;
    const path = join(directory, entry.name);
    if (entry.isDirectory()) result.push(...walk(path, suffix));
    else if (entry.isFile() && entry.name.endsWith(suffix)) result.push(path);
  }
  return result;
}

function verify() {
  const goFiles = modules.flatMap((module) => walk(join(root, module), ".go"));
  const unformatted = run("gofmt", ["-l", ...goFiles], { capture: true });
  if (unformatted) fail(`gofmt required:\n${unformatted}`);
  for (const module of modules) {
    const cwd = join(root, module);
    run("go", ["vet", "./..."], { cwd });
    run("go", ["test", "./..."], { cwd });
  }
  for (const plugin of plugins) {
    const directory = join(root, "plugins", plugin.slug);
    const agent = readFileSync(join(directory, "agent.md"));
    if (!agent.length || !new TextDecoder("utf-8", { fatal: true }).decode(agent).trim()) {
      fail(`${plugin.slug}/agent.md must be non-empty UTF-8`);
    }
    const manifest = readFileSync(join(directory, "syntropy.plugin.yaml"), "utf8");
    if (manifest.includes("\t")) fail(`${plugin.slug}/syntropy.plugin.yaml contains a tab`);
    if (!/^\s{2}instructions:\s+agent\.md\s*$/mu.test(manifest)) {
      fail(`${plugin.slug} does not declare agent.md`);
    }
    if (!/^schemaVersion:\s*syntropy\.plugin\/v2\s*$/mu.test(manifest)) {
      fail(`${plugin.slug} does not declare schemaVersion syntropy.plugin/v2`);
    }
    const views = [...manifest.matchAll(/^  - id:\s*(\S+)\s*\n\s+kind:\s*app\s*\n\s+entry:\s*(\S+)\s*$/gmu)];
    if (!views.length) fail(`${plugin.slug} must declare at least one kind: app HTML view`);
    for (const [, viewId, entry] of views) {
      if (!entry.endsWith(".html")) fail(`${plugin.slug} view ${viewId} must be a standalone HTML entry`);
      const viewPath = join(directory, entry);
      if (!existsSync(viewPath)) fail(`${plugin.slug} view ${viewId} entry ${entry} does not exist`);
      const html = readFileSync(viewPath, "utf8");
      if (!/<script[^>]+type=["']module["'][^>]+src=["']\.\/app\.js["']/u.test(html)) {
        fail(`${plugin.slug} view ${entry} must load ./app.js as a module`);
      }
    }
    const uiDirectory = join(directory, "ui");
    if (existsSync(uiDirectory)) {
      for (const file of walk(uiDirectory, ".js")) {
        const source = readFileSync(file, "utf8");
        const relativePath = relative(directory, file);
        if (relativePath.endsWith("client.js")) fail(`${plugin.slug} still contains legacy ${relativePath}`);
        if (relativePath.endsWith("agent-handoff.js")) fail(`${plugin.slug} still contains ${relativePath}`);
        if (/export\s+(async\s+)?function\s+mount\s*\(/u.test(source)) {
          fail(`${plugin.slug} ${relativePath} still exports mount(context); use standalone window.syntropyPluginApp.invoke instead`);
        }
      }
    }
  }
}

function versionOf(plugin) {
  const manifest = readFileSync(
    join(root, "plugins", plugin.slug, "syntropy.plugin.yaml"),
    "utf8",
  );
  const match = /^version:\s*([^\s#]+)\s*$/mu.exec(manifest);
  if (!match) fail(`cannot read ${plugin.slug} version`);
  return match[1];
}

function manifestIDOf(plugin) {
  const manifest = readFileSync(
    join(root, "plugins", plugin.slug, "syntropy.plugin.yaml"),
    "utf8",
  );
  const match = /^id:\s*([^\s#]+)\s*$/mu.exec(manifest);
  if (!match) fail(`cannot read ${plugin.slug} id`);
  return match[1];
}

function sha256(path) {
  return `sha256:${createHash("sha256").update(readFileSync(path)).digest("hex")}`;
}

function pack(staging, output) {
  run(
    "go",
    ["run", "./cmd/syntropy-plugin", "pack", "--source", staging, "--output", output],
    { cwd: join(root, "tooling", "syp") },
  );
  run("go", ["run", "./cmd/syntropy-plugin", "verify", "--input", output], {
    cwd: join(root, "tooling", "syp"),
  });
}

function build() {
  verify();
  rmSync(dist, { recursive: true, force: true });
  mkdirSync(dist, { recursive: true });
  const catalog = { schemaVersion: 1, generatedAt: new Date().toISOString(), plugins: [] };
  for (const plugin of plugins) {
    const source = join(root, "plugins", plugin.slug);
    const staging = join(dist, "staging", plugin.slug);
    mkdirSync(staging, { recursive: true });
    cpSync(join(source, "syntropy.plugin.yaml"), join(staging, "syntropy.plugin.yaml"));
    cpSync(join(source, "agent.md"), join(staging, "agent.md"));
    cpSync(join(source, "icon.svg"), join(staging, "icon.svg"));
    cpSync(join(source, "ui"), join(staging, "ui"), { recursive: true });
    for (const target of targets) {
      const name = target.goos === "windows" ? `${plugin.binary}.exe` : plugin.binary;
      const output = join(staging, "bin", target.platform, name);
      mkdirSync(dirname(output), { recursive: true });
      run(
        "go",
        [
          "build",
          "-trimpath",
          "-buildvcs=false",
          "-ldflags=-buildid=",
          "-o",
          output,
          plugin.command,
        ],
        {
          cwd: source,
          env: { CGO_ENABLED: "0", GOOS: target.goos, GOARCH: target.goarch },
        },
      );
      if (target.goos !== "windows") chmodSync(output, 0o755);
    }
    const version = versionOf(plugin);
    const output = join(dist, `${plugin.slug}-${version}.syp`);
    const repeat = `${output}.repeat`;
    pack(staging, output);
    pack(staging, repeat);
    const digest = sha256(output);
    if (digest !== sha256(repeat)) fail(`${plugin.slug} package is not deterministic`);
    rmSync(repeat, { force: true });
    catalog.plugins.push({
      id: manifestIDOf(plugin),
      version,
      file: relative(dist, output).replaceAll("\\", "/"),
      digest,
      bytes: statSync(output).size,
      platforms: targets.map((target) => target.platform),
    });
  }
  writeFileSync(join(dist, "catalog.json"), `${JSON.stringify(catalog, null, 2)}\n`);
}

const command = process.argv[2] ?? "verify";
if (command === "verify") verify();
else if (command === "build") build();
else fail(`unknown command ${command}; expected verify or build`);

