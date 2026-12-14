"use strict";

const test = require("node:test");
const assert = require("node:assert/strict");
require("../ui/util.js");
const T = require("../ui/tools-logic.js");

const HOSTILE = '<img src=x onerror=alert(1)>';

test("app route filters, redesigned layout, and escaping stay clean", function () {
  const apps = [
    { id: "a", name: "Windsurf", exeName: "Windsurf.exe", appRoot: "C:\\Program Files\\Windsurf", matchMode: "dir", policy: "dedicated", running: true, processCount: 3 },
    { id: "b", name: "Discord", exeName: "Discord.exe", appRoot: "C:\\Users\\me\\Discord", matchMode: "dir", policy: "default", running: true, processCount: 1 },
    { id: "c", name: HOSTILE, exeName: "Notes.exe", appRoot: HOSTILE, matchMode: "dir", policy: "direct", running: false, processCount: 0 }
  ];
  assert.equal(T.filterApps(apps, "disc", "all").length, 1);
  assert.equal(T.filterApps(apps, "", "configured").length, 2);
  assert.equal(T.filterApps(apps, "", "running").length, 2);
  assert.equal(T.configuredCount(apps), 2);

  const html = T.pageHTML([], { apps: apps, tun: { enabled: false, serviceInstalled: true, serviceRunning: true }, filter: "all" });
  assert.match(html, /免 TUN 精准模式/);
  assert.match(html, /服务运行中/);
  assert.match(html, /卸载服务/);
  assert.equal(html.includes("安装服务"), false);
  assert.match(html, /Windsurf/);
  assert.match(html, /class="list route-list"/);
  assert.match(html, /class="app-av"/);
  assert.equal(html.includes("常用 AI 工具"), false);
  assert.equal(html.includes("backdrop-filter"), false);
  assert.equal(html.includes("<img"), false);
  assert.match(html, /&lt;img src=x onerror=alert\(1\)&gt;/);
  assert.match(html, /id="route-filter"/);
  assert.match(html, /data-v="all"/);
  assert.match(html, /data-v="configured"/);
  assert.match(html, /data-v="running"/);
  assert.match(html, /seg-thumb/);
  assert.match(html, /data-v="dedicated"/);
  assert.match(html, /route-del ghost/);

  const topbar = T.topbarHTML();
  assert.match(topbar, /id="rtRefresh"/);
  assert.match(topbar, /id="rtAdd"/);
  assert.equal(topbar.includes("还原全部"), false);
  assert.equal(topbar.includes("同步已开启"), false);

  const payload = T.routePayload({ id: "windsurf", name: "Windsurf", exeName: "Windsurf.exe", appRoot: "C:\\Program Files\\Windsurf", matchMode: "dir" }, "proxy");
  assert.equal(payload.exeName, "Windsurf.exe");
  assert.equal(payload.appRoot, "C:\\Program Files\\Windsurf");
  assert.equal(payload.matchMode, "dir");
  assert.equal(payload.policy, "proxy");
  assert.equal(payload.enabled, true);

  const sigA = T.routingSignature({ apps: apps, query: "", filter: "all", tun: { enabled: false } });
  const sigB = T.routingSignature({ apps: apps, query: "disc", filter: "all", tun: { enabled: false } });
  assert.notEqual(sigA, sigB);
});

test("TUN preference alone does not claim active interception", function () {
  const state = { apps: [], tun: { enabled: true, active: false, serviceInstalled: true } };
  const before = T.routingSignature(state);
  assert.match(T.pageHTML([], state), /TUN 尚未运行/);
  assert.doesNotMatch(T.pageHTML([], state), /虚拟网卡已接管/);
  state.tun.active = true;
  assert.notEqual(before, T.routingSignature(state));
  assert.match(T.pageHTML([], state), /虚拟网卡已接管/);
});
