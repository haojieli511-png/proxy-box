"use strict";

const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");

test("workspace panels share glass while repeated node and process rows avoid blur", function () {
  const css = fs.readFileSync(path.join(__dirname, "..", "ui", "styles.css"), "utf8");
  const layers = css.split("}").filter(function (rule) { return rule.includes("backdrop-filter:"); });
  const panel = layers.find(function (rule) { return rule.includes(".ch-tile"); });
  assert.ok(panel);
  assert.match(panel, /\.card\b/);
  assert.match(panel, /-webkit-backdrop-filter:\s*blur\(20px\)/);
  assert.match(panel, /\sbackdrop-filter:\s*blur\(20px\)/);
  assert.match(css, /\.side,[^{}]+\.toast\s*\{[^}]*backdrop-filter:\s*blur\(24px\)/);
  for (const rule of layers) assert.doesNotMatch(rule, /\.(nd-card|nd-tr|route-row|drow)\b/);
});

test("the workspace respects reduced motion and switches to compact navigation", function () {
  const css = fs.readFileSync(path.join(__dirname, "..", "ui", "styles.css"), "utf8");
  assert.match(css, /@media \(prefers-reduced-motion: reduce\)[^{]*\{[^}]*animation: none/);
  assert.match(css, /@keyframes fade-in-up/);
  assert.match(css, /\.aurora i\s*\{[^}]*filter:\s*blur\((?:[89]\d|\d{3})px\)/);
  assert.match(css, /@media \(max-width: 660px\)[\s\S]*\.nav\s*\{\s*flex-direction: row/);
});

test("glass specular rim stays inside a mask supports query and ignores clicks", function () {
  const css = fs.readFileSync(path.join(__dirname, "..", "ui", "styles.css"), "utf8");
  assert.match(css, /@supports\s*\(\([^)]*-webkit-mask-composite:\s*xor[^)]*\)\s*or\s*\([^)]*mask-composite:\s*exclude[^)]*\)\)\s*\{[\s\S]*\.glass::after\s*\{[^}]*pointer-events:\s*none/);
  const rim = css.match(/\.glass::after\s*\{([^}]*)\}/);
  assert.ok(rim, "missing .glass::after");
  assert.match(rim[1], /linear-gradient\(145deg, var\(--glass-stroke-hi\) 0%, var\(--glass-stroke-cool\) 24%, var\(--glass-stroke-mid\) 56%, var\(--glass-stroke-warm\) 84%, var\(--glass-stroke-fade\) 100%\)/);
  assert.equal(rim[1].includes("--glass-rim-cool"), false);
  assert.equal(rim[1].includes("--glass-rim-warm"), false);
  assert.match(css, /--glass-shadow:\s*0 0 0 0\.5px rgba\(0, 0, 0, 0\.06\)/);
  assert.match(css, /--glass-float-shadow:\s*0 0 0 0\.5px rgba\(0, 0, 0, 0\.06\)/);
  assert.match(css, /--glass-shadow:\s*0 0 0 0\.5px rgba\(0, 0, 0, 0\.55\)/);
});

test("selected node card shadow stays inside the border box", function () {
  const css = fs.readFileSync(path.join(__dirname, "..", "ui", "styles.css"), "utf8");
  const card = css.match(/\.nd-card\.is-sel\s*\{([^}]*)\}/);
  assert.ok(card, "missing .nd-card.is-sel");
  const shadow = card[1].match(/box-shadow:\s*([^;]+)/);
  assert.ok(shadow, "missing selected box-shadow");
  shadow[1].split(",").forEach(function (part) {
    assert.match(part.trim(), /^inset\b/);
  });
  assert.equal(/transform\s*:/.test(card[1]), false);
  assert.match(css, /\.nd-card\s*\{[^}]*content-visibility:\s*auto/);
  const row = css.match(/\.nd-tr\.is-sel\s*\{([^}]*)\}/);
  assert.ok(row, "missing .nd-tr.is-sel");
  assert.match(row[1], /background:\s*var\(--tint-wash\)/);
  assert.equal(/height\s*:|box-shadow\s*:|transform\s*:/.test(row[1]), false);
});

test("form and monitoring pickers share the shell menu instead of opening a system select", function () {
  const ui = path.join(__dirname, "..", "ui");
  for (const file of fs.readdirSync(ui).filter(name => /\.(js|html)$/.test(name))) {
    assert.doesNotMatch(fs.readFileSync(path.join(ui, file), "utf8"), /<(select|datalist)\b|createElement\(["']select["']\)/i, file);
  }
  for (const [file, keys] of [["policy.js",["ruleType","rulePolicy"]],["monitor.js",["connScope"]]]) {
    const text = fs.readFileSync(path.join(ui,file), "utf8");
    for (const id of keys) {
      assert.ok(text.includes('PB.choiceHTML("' + id + '"'), id);
      assert.ok(text.includes('PB.mountChoice(') && text.includes('querySelector("#'+id+'")'), id);
    }
  }
});

test("scrolling fades the page edge without switching the toolbar surface", function () {
  const ui = path.join(__dirname, "..", "ui");
  const css = fs.readFileSync(path.join(ui, "styles.css"), "utf8");
  assert.doesNotMatch(css, /\.topbar\.is-scrolled/);
  assert.match(css, /\.topbar\s*\{[^}]*background:\s*transparent/);
  const scroll = css.match(/\.scroll\s*\{([^}]*)\}/)[1];
  assert.match(scroll, /mask-image:\s*linear-gradient\(transparent, #000 var\(--fade\)\)/);
  assert.match(scroll, /padding:\s*var\(--fade\)/);
  assert.match(scroll, /scroll-padding-block:\s*var\(--fade\)/);
});
