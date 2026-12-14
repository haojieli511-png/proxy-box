"use strict";

const test = require("node:test");
const assert = require("node:assert/strict");
const monitor = require("../ui/monitor.js");
const u = require("../ui/util.js");
const tools = require("../ui/tools-logic.js");

test("traffic uses elapsed time and discards resets or long gaps", function () {
  const first = monitor.sample(null, { uploadTotal: 20, downloadTotal: 100, count: 2 }, 200);
  assert.equal(first.rx, null);
  const next = monitor.sample(first, { uploadTotal: 420, downloadTotal: 300, connections: [{}] }, 2200);
  assert.equal(next.rx, 100);
  assert.equal(next.tx, 200);
  assert.equal(next.count, 1);
  assert.equal(monitor.sample(next, { uploadTotal: 10, downloadTotal: 2 }, 2700).tx, null);
  assert.equal(monitor.sample(next, { uploadTotal: 800, downloadTotal: 900 }, 20000).rx, null);
  assert.throws(() => monitor.sample(null, {}, 100));
});

test("classify actual chains, aggregate by process and bound closed history", function () {
  const rows = [
    { id: "a", process: "IDE", chains: ["JP", "⚡ AI-Auto", "🤖 AI-IDE"], upload: 51, download: 100 },
    { id: "b", process: "IDE", chains: ["US", "PB-PIN-001"], upload: 4, download: 25 },
    { id: "c", process: "", chains: ["DIRECT", "PROXY"], upload: 0, download: 1 }
  ];
  const groups = monitor.aggregate(rows);
  assert.deepEqual([...groups[0].routes], ["专属", "指定节点"]);
  assert.equal(groups[0].up, 55);
  assert.equal(groups[0].down, 125);
  assert.equal(groups[1].name, "未知应用");
  assert.equal(monitor.channel(rows[2]), "直连");
  const recent = monitor.mergeClosed(Array(300).fill(rows[1]), rows, rows.slice(1), 912);
  assert.equal(recent.length, 300);
  assert.equal(recent[0].closed, 912);
  assert.equal(recent[0].id, "a");
  assert.equal(rows[0].closed, undefined);
});

test("pin and website labels escape provider-controlled names", function () {
  const name = "<img src=x onerror=alert(1)>";
  const app = { id: "ide", enabled: true, name: "Editor", exeName: "test", node: name, policy: "node", missing: true };
  const html = tools.pageHTML([], { apps: [app] });
  assert.match(html, /节点缺失/);
  assert.match(html, /data-act="pin-node"/);
  assert.doesNotMatch(html, /<img/);
  assert.match(html, /&lt;img/);
  const PB = { esc: u.esc, ic: u.ic, sw: u.sw };
  const code = require("node:fs").readFileSync(require("node:path").join(__dirname, "../ui/policy.js"), "utf8");
  require("node:vm").runInNewContext(code, { PB });
  const sites = PB.policy.sitesHTML("", [{ ...app, domain: "example.org", matchMode: "suffix" }], "");
  assert.match(sites, /含所有子域名/);
  assert.match(sites, /节点缺失/);
  assert.doesNotMatch(sites, /<img/);
});
