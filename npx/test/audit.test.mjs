import { test } from "node:test";
import assert from "node:assert/strict";
import { execFileSync, spawnSync } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { loadData, scanProject, addedLines, hostHits, sdkHits, globsToRegExps, joinNames, productName } from "../lib/audit.mjs";

const HERE = path.dirname(fileURLToPath(import.meta.url));
const BIN = path.join(HERE, "../bin/privatize.mjs");
const FIX = (n) => path.join(HERE, "fixtures", n);
const data = loadData(path.join(HERE, "../data"));
const run = (...args) => spawnSync(process.execPath, [BIN, ...args], { encoding: "utf8" });
const ids = (r) => r.findings.map((f) => f.company.id).sort();

test("Expo / React Native app: AppsFlyer and Google Analytics for Firebase", async () => {
  const r = await scanProject(FIX("expo-app"), data);
  assert.deepEqual(ids(r), ["appsflyer", "google-analytics"]);
  const af = r.findings.find((f) => f.company.id === "appsflyer");
  assert.deepEqual(af.where[0], { file: "package.json", line: 9, what: "react-native-appsflyer" });
  assert.ok(af.typically_collects.length > 0);
});

test("iOS Podfile: Meta (Facebook) SDK", async () => {
  const r = await scanProject(FIX("ios-app"), data);
  assert.deepEqual(ids(r), ["meta"]);
  assert.equal(r.findings[0].where[0].file, "ios/Podfile");
  assert.deepEqual(r.findings[0].products, ["Meta (Facebook) SDK"]);
});

test("Android build.gradle: Google Mobile Ads", async () => {
  const r = await scanProject(FIX("android-app"), data);
  assert.deepEqual(ids(r), ["google-ads"]);
  assert.equal(r.findings[0].company.risk, "high");
});

test("clean project: nothing, and docs aren't read for hosts", async () => {
  const r = await scanProject(FIX("clean"), data);
  assert.equal(r.findings.length, 0);
});

test("CLI: audit --json carries the stamp and store hints", () => {
  const p = run("audit", FIX("expo-app"), "--json");
  assert.equal(p.status, 0, p.stderr);
  const j = JSON.parse(p.stdout);
  assert.equal(j.count, 2);
  assert.ok(j.list_version && j.updated_at && Array.isArray(j.sources));
  assert.ok(j.store_hints.apple.types.includes("Device ID"));
  assert.ok(j.store_hints.google.purposes.length > 0);
});

test("CLI: --fail-on data-collectors exits 1 only when something is found", () => {
  assert.equal(run("audit", FIX("ios-app"), "--fail-on", "data-collectors").status, 1);
  assert.equal(run("audit", FIX("clean"), "--fail-on", "data-collectors").status, 0);
  assert.equal(run("audit", FIX("expo-app"), "--fail-on", "high-risk").status, 0); // medium risk only
  assert.equal(run("audit", FIX("android-app"), "--fail-on=high-risk").status, 1);
  assert.equal(run("audit", FIX("clean"), "--fail-on", "everything").status, 2);
});

test("CLI: who and --version", () => {
  const p = run("who", "graph.facebook.com", "example.com", "--json");
  const j = JSON.parse(p.stdout);
  assert.equal(j.data[0].company.name, "Meta");
  assert.equal(j.data[1].kind, "unlisted");
  assert.ok(j.list_version);
  assert.match(run("--version").stdout, /^privatize \d+\.\d+\.\d+ \(lists \d{4}-\d{2}-\d{2}/);
  assert.match(run("who", "app.appsflyer.com").stdout, /AppsFlyer/);
});

test("parsers: dependency formats", () => {
  const L = (...t) => t.map((text, i) => ({ line: i + 1, text }));
  const names = (f, ...t) => sdkHits(f, L(...t), data.sdkIndex).map((h) => h.sdk.id);
  assert.deepEqual(names("app/build.gradle.kts", '    implementation("com.appsflyer:af-android-sdk:6.15.0")'), ["appsflyer"]);
  assert.deepEqual(names("gradle/libs.versions.toml", 'ads = { module = "com.google.android.gms:play-services-ads", version.ref = "ads" }'), ["google-mobile-ads"]);
  assert.deepEqual(names("Podfile.lock", "  - FBSDKCoreKit (17.0.0):"), ["meta-sdk"]);
  assert.deepEqual(names("Package.resolved", '      "location" : "https://github.com/facebook/facebook-ios-sdk",'), ["meta-sdk"]);
  assert.deepEqual(names("Package.swift", '.package(url: "https://github.com/AppsFlyerSDK/AppsFlyerFramework.git", from: "6.0.0"),'), ["appsflyer"]);
  assert.deepEqual(names("requirements.txt", "sentry-sdk[flask]==2.19.0", "# mixpanel"), ["sentry"]);
  assert.deepEqual(names("pyproject.toml", '  "posthog>=3.0",'), ["posthog"]);
  assert.deepEqual(names("pubspec.yaml", "  firebase_analytics: ^11.0.0"), ["firebase-analytics"]);
  assert.deepEqual(names("yarn.lock", '"@react-native-firebase/analytics@^21.0.0":'), ["firebase-analytics"]);
  assert.deepEqual(names("package-lock.json", '    "node_modules/react-native-appsflyer": {'), ["appsflyer"]);
  assert.deepEqual(names("pnpm-lock.yaml", "  /mixpanel-browser@2.55.0:"), ["mixpanel"]);
  const maybe = sdkHits("package.json", L('    "firebase": "^11.0.0",'), data.sdkIndex);
  assert.equal(maybe[0].maybe, true);
});

test("hosts: URLs, protocol-relative links, quoted names; not file names", () => {
  const hits = hostHits("index.html", [
    { line: 3, text: `<script src="https://connect.facebook.net/en_US/fbevents.js"></script>` },
    { line: 4, text: `s.src = "//static.hotjar.com/c/hotjar-1.js"; load("main.py"); const h = "cdn.segment.com";` },
    { line: 5, text: "fetch(`https://${host}/x`)" },
  ]).map((h) => h.host);
  assert.deepEqual(hits, ["connect.facebook.net", "static.hotjar.com", "cdn.segment.com"]);
  assert.equal(productName("www.googletagmanager.com"), "Google Tag Manager");
  assert.equal(hostHits("README.md", [{ line: 1, text: "https://connect.facebook.net" }]).length, 0);
});

test("diff helpers and globs", () => {
  const patch = "@@ -1,2 +1,4 @@\n line one\n+added two\n-removed\n+added three\n context\n";
  assert.deepEqual(addedLines(patch), [{ line: 2, text: "added two" }, { line: 3, text: "added three" }]);
  const [a, b] = globsToRegExps(["docs/**", "*.min.js"]);
  assert.ok(a.test("docs/x/y.html") && !a.test("src/docs.js"));
  assert.ok(b.test("web/vendor/a.min.js") && !b.test("a.js"));
  assert.equal(joinNames(["Meta Pixel", "Hotjar", "AppsFlyer SDK"]), "Meta Pixel, Hotjar and AppsFlyer SDK");
});

test("vendored lookup.mjs matches lists/lib/lookup.mjs when the lists folder is next to this package", () => {
  const src = path.join(HERE, "../../lists/lib/lookup.mjs");
  if (!fs.existsSync(src)) return;
  assert.equal(fs.readFileSync(path.join(HERE, "../lib/lookup.mjs"), "utf8"), fs.readFileSync(src, "utf8"));
});

test("package.json with several packages on one line, or all on one line", async () => {
  const dir = fs.mkdtempSync(path.join(process.env.TMPDIR || "/tmp", "privatize-"));
  try {
    const deps = { react: "^19.0.0", "react-native-appsflyer": "^6.15.0", "@sentry/react-native": "^6.0.0", "mixpanel-browser": "^2.0.0" };
    for (const text of [JSON.stringify({ name: "shop", dependencies: deps }), `{\n  "dependencies": ${JSON.stringify(deps)}\n}`]) {
      fs.writeFileSync(path.join(dir, "package.json"), text);
      assert.deepEqual(ids(await scanProject(dir, data)), ["appsflyer", "mixpanel", "sentry"]);
    }
  } finally { fs.rmSync(dir, { recursive: true }); }
});

test("commented-out lines don't count, and Pipfile is read", () => {
  const got = (file, text) => sdkHits(file, [{ line: 1, text }], data.sdkIndex).map((h) => h.sdk.id);
  assert.deepEqual(got("app/build.gradle", "    // implementation 'com.flurry.android:analytics:14.4.0'"), []);
  assert.deepEqual(got("app/build.gradle", "    implementation 'com.flurry.android:analytics:14.4.0'"), ["flurry"]);
  assert.deepEqual(got("Pipfile", 'amplitude-analytics = "*"'), ["amplitude"]);
});
