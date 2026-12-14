"use strict";

const test = require("node:test");
const assert = require("node:assert/strict");
const U = require("../ui/util.js");

const NAV = [
  ["overview", "总览", "1"],
  ["nodes", "代理节点", "2"],
  ["subs", "订阅管理", "3"],
  ["tools", "智能分流", "4"],
  ["diag", "连接诊断", "5"],
  ["settings", "设置", "6"]
];

function fakeDocument() {
  const nav = NAV.map(function (item) {
    return {
      title: "",
      getAttribute: function (key) {
        return key === "data-tab" ? item[0] : null;
      }
    };
  });
  const search = { placeholder: "" };
  return {
    nav: nav,
    search: search,
    querySelectorAll: function (selector) {
      if (selector === ".nav-item") return nav;
      if (selector === "[data-search]") return [search];
      return [];
    }
  };
}

test("shortcut hints use ⌘ on macOS and Ctrl everywhere else, including a missing platform", function () {
  assert.equal(U.shortcutChord(undefined, "1"), "Ctrl+1");
  assert.equal(U.shortcutChord(null, "F"), "Ctrl+F");
  assert.equal(U.shortcutChord({}, "1"), "Ctrl+1");
  assert.equal(U.shortcutChord({ os: "windows" }, "6"), "Ctrl+6");
  assert.equal(U.shortcutChord({ os: "linux" }, "1"), "Ctrl+1");
  assert.equal(U.shortcutChord({ os: "freebsd" }, "F"), "Ctrl+F");
  assert.equal(U.shortcutChord({ os: "darwin" }, "1"), "⌘1");
  assert.equal(U.shortcutChord({ os: "darwin" }, "F"), "⌘F");
  assert.equal(U.searchPlaceholder({ os: "darwin" }), "搜索节点、协议、地区  (⌘F)");
  assert.equal(U.searchPlaceholder(undefined), "搜索节点、协议、地区  (Ctrl+F)");

  const mac = fakeDocument();
  U.applyShortcutHints(mac, { os: "darwin" });
  assert.deepEqual(mac.nav.map(function (btn) { return btn.title; }), [
    "总览  ⌘1",
    "代理节点  ⌘2",
    "订阅管理  ⌘3",
    "智能分流  ⌘4",
    "连接诊断  ⌘5",
    "设置  ⌘6"
  ]);
  assert.equal(mac.search.placeholder, "搜索节点、协议、地区  (⌘F)");

  const win = fakeDocument();
  U.applyShortcutHints(win, undefined);
  assert.equal(win.nav[0].title, "总览  Ctrl+1");
  assert.equal(win.nav[5].title, "设置  Ctrl+6");
  assert.equal(win.search.placeholder, "搜索节点、协议、地区  (Ctrl+F)");
  U.applyShortcutHints(null, { os: "darwin" });
});
