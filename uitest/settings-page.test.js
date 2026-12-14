"use strict";

const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");

function el(tag, props) {
  const node = {
    tag: String(tag || "").toUpperCase(),
    className: "",
    text: "",
    attrs: {},
    children: [],
    parent: null,
    value: "",
    hidden: false,
    disabled: false,
    setAttribute(key, value) { this.attrs[key] = String(value); },
    getAttribute(key) { return this.attrs[key]; },
    appendChild(child) {
      if (!child) return child;
      if (child.parent) child.parent.children = child.parent.children.filter(function (item) { return item !== child; });
      child.parent = this;
      this.children.push(child);
      return child;
    },
    addEventListener() {}
  };
  Object.defineProperty(node, "textContent", {
    get() { return this.text + this.children.map(function (child) { return child.textContent || ""; }).join(""); },
    set(value) { this.text = String(value); }
  });
  const p = props || {};
  if (p.class) node.className = p.class;
  if (p.text != null) node.textContent = String(p.text);
  if (p.attrs) {
    Object.keys(p.attrs).forEach(function (key) {
      if (p.attrs[key] != null && p.attrs[key] !== false) node.setAttribute(key, p.attrs[key]);
    });
  }
  if (p.on) {
    Object.keys(p.on).forEach(function (key) {
      if (typeof p.on[key] === "function") node[key] = p.on[key];
    });
  }
  if (node.attrs.value != null) node.value = node.attrs.value;
  for (let i = 2; i < arguments.length; i++) if (arguments[i]) node.appendChild(arguments[i]);
  return node;
}

function walk(node, out) {
  out.push(node);
  (node.children || []).forEach(function (child) { walk(child, out); });
  return out;
}

function saveBar(root) {
  return walk(root, []).find(function (node) { return node.attrs && node.attrs.id === "saveBar"; });
}

function field(root, label) {
  return walk(root, []).find(function (node) {
    return node.tag === "INPUT" && node.attrs["aria-label"] === label;
  });
}

function mount(config, platform) {
  require("../ui/util.js");
  const PB = {
    el: el,
    state: {
      core: { mixedPort: 27890, controllerPort: 27891, aiDedicatedPort: 27892, speedTestPort: 27893, settings: {} },
      snapshot: { activeClient: {}, appConfig: config },
      version: "v1.4.0",
      releasesUrl: "",
      update: null,
      phase: "stopped",
      platform: platform
    },
    theme: { get() { return "auto"; }, set() {} },
    registerTab(id, tab) { this.tab = tab; },
    goTab() {},
    api() { return Promise.resolve({}); },
    toast() {},
    topbar() {},
    setChannel() {},
    ic() { return ""; },
    onInput(input, fn) { input.onInput = fn; return function () {}; },
    mountSeg() {},
    current() { return "settings"; },
    refreshSnapshot() { return Promise.resolve(this.state.snapshot); }
  };
  global.PB = PB;
  require("../ui/settings-logic.js");
  const source = fs.readFileSync(path.join(__dirname, "../ui/tab-settings.js"), "utf8");
  eval(source);
  const root = el("div");
  PB.tab.enter(root);
  return { PB: PB, root: root };
}

test("a clean settings page shows no unsaved bar", function () {
  const configs = [
    {},
    {
      delayTestURL: " http://www.gstatic.com/generate_204 ",
      speedTestURL: "",
      speedTestMaxMB: "10",
      autoOptimizeNode: null,
      minimizeToTray: true
    },
    {
      speedTestMaxMB: 10,
      delayTestURL: "http://www.gstatic.com/generate_204",
      speedTestURL: "https://speed.cloudflare.com/__down?bytes=10485760",
      customCursorExe: "",
      autoSyncOnChange: true,
      syncUserEnv: false
    }
  ];
  configs.forEach(function (config) {
    const page = mount(config);
    const bar = saveBar(page.root);
    assert.ok(bar, "save bar exists");
    assert.equal(bar.className.includes("show"), false, JSON.stringify(config));
    const delay = field(page.root, "延迟测试地址");
    assert.equal(delay.value, String(config.delayTestURL || "").trim());
  });
});

test("the glass slider applies immediately and leaves the draft clean", function () {
  const page = mount({});
  let level = 41;
  page.PB.glass = {
    get: function () { return level; },
    set: function (n) { level = n; }
  };
  page.PB.tab.enter(page.root);
  const nodes = walk(page.root, []);
  const range = nodes.find(function (node) { return node.tag === "INPUT" && node.attrs.type === "range"; });
  const label = nodes.find(function (node) { return node.attrs && node.attrs.id === "stGlassVal"; });
  assert.ok(range);
  assert.equal(range.value, "41");
  assert.equal(range.attrs["aria-label"], "玻璃透明度");
  assert.equal(label.textContent, "41");
  assert.equal(page.root.textContent.includes("调节侧栏和浮层的透明度"), true);
  range.value = "88";
  range.input();
  assert.equal(level, 88);
  assert.equal(label.textContent, "88");
  assert.equal(saveBar(page.root).className.includes("show"), false);
});

test("an equivalent sync does not mark settings dirty, and an edit does", function () {
  const page = mount({
    delayTestURL: "http://www.gstatic.com/generate_204",
    speedTestURL: "",
    speedTestMaxMB: 10,
    autoOptimizeNode: true,
    autoSyncOnChange: true,
    syncUserEnv: false,
    minimizeToTray: true
  });
  page.PB.state.snapshot.appConfig = {
    minimizeToTray: true,
    syncUserEnv: false,
    autoSyncOnChange: true,
    autoOptimizeNode: true,
    speedTestMaxMB: "10",
    speedTestURL: "",
    delayTestURL: "http://www.gstatic.com/generate_204"
  };
  page.PB.tab.onSSE({ type: "sync" });
  assert.equal(saveBar(page.root).className.includes("show"), false);
  const delay = field(page.root, "延迟测试地址");
  delay.value = "http://example.test/204";
  delay.onInput(delay.value, delay);
  assert.equal(saveBar(page.root).className.includes("show"), true);
  const speed = field(page.root, "下载测速 URL");
  page.PB.state.snapshot.appConfig = {
    delayTestURL: "http://www.gstatic.com/generate_204",
    speedTestURL: "https://speed.cloudflare.com/__down?bytes=10485760",
    speedTestMaxMB: 25
  };
  page.PB.tab.onSSE({ type: "sync" });
  assert.equal(field(page.root, "延迟测试地址"), delay);
  assert.equal(delay.value, "http://example.test/204");
  assert.equal(speed.value, "https://speed.cloudflare.com/__down?bytes=10485760");
  assert.equal(saveBar(page.root).className.includes("show"), true);
});

test("settings copy follows platform and treats a missing platform as Windows", function () {
  function texts(platform) {
    const page = mount({}, platform);
    assert.equal(page.root.textContent.includes("应用路径"),false);
    assert.equal(page.root.textContent.includes("可执行文件路径"),false);
    const env = walk(page.root, []).find(function (node) {
      return node.tag === "BUTTON" && node.attrs.role === "switch" && /环境变量/.test(node.attrs["aria-label"] || "");
    });
    const imported = walk(page.root, []).find(function (node) {
      return node.tag === "BUTTON" && /导入 mihomo/.test(node.textContent || "");
    });
    return {
      env: env && env.attrs["aria-label"],
      title: env && env.parent && env.parent.textContent,
      imported: imported && imported.textContent
    };
  }
  assert.deepEqual(texts(undefined), {
    env: "写入 Windows 用户环境变量",
    title: "写入 Windows 用户环境变量让新打开的终端默认走专属通道",
    imported: "导入 mihomo.exe / .zip"
  });
  const mac = texts({ os: "darwin" });
  assert.equal(mac.env, "同步写入 Shell 环境变量 (~/.zshrc / ~/.bashrc)");
  assert.equal(mac.imported, "导入 mihomo / .gz / .zip");
  const linux = texts({ os: "linux" });
  assert.equal(linux.env, "同步写入 Shell 环境变量 (~/.zshrc / ~/.bashrc)");
  assert.equal(linux.imported, "导入 mihomo / .gz / .zip");
  assert.equal(texts({ os: "freebsd" }).imported, "导入 mihomo.exe / .zip");
});

test("selection comparison exposes separate switches and steppers in place of executable paths", function () {
  const page = mount({ autoOptimizeNode: false, customCursorExe: "old.exe" });
  const nodes = walk(page.root, []);
  const get = label => nodes.find(n => n.attrs && n.attrs["aria-label"] === label);
  assert.ok(page.root.textContent.includes("智能选线"));
  assert.equal(page.root.textContent.includes("应用路径"), false);
  assert.equal(get("专属通道自动优选").attrs["aria-checked"], "false");
  assert.equal(get("日常代理自动优选").attrs["aria-checked"], "true");
  get("增加日常代理 · 自动延迟检测周期").click();
  assert.equal(get("日常代理 · 自动延迟检测周期").value, "4");
  assert.equal(get("专属通道 · 自动延迟检测周期").value, "3");
  get("专属通道 · 故障重试间隔").onInput("4");
  assert.ok(page.root.textContent.includes("请输入 5～60 的整数"));
  get("专属通道 · 故障重试间隔").onInput("5");
  assert.ok(!page.root.textContent.includes("请输入 5～60 的整数"));
});
