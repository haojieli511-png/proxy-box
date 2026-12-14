(function (root, factory) {
  "use strict";
  var api = factory();
  if (typeof module !== "undefined" && module && module.exports) module.exports = api;
  if (root) root.PBSettings = api;
})(typeof globalThis !== "undefined" ? globalThis : this, function () {
  "use strict";

  var KEYS = [
    "delayTestURL",
    "speedTestURL",
    "speedTestMaxMB",
    "customCursorExe",
    "customAntigravityExe",
    "customCodexExe",
    "autoOptimizeNode",
    "autoOptimizeDaily",
    "autoSyncOnChange",
    "syncUserEnv",
    "minimizeToTray"
  ];
  var URL_KEYS = ["delayTestURL", "speedTestURL"];
  var BOOL_KEYS = ["autoOptimizeDaily", "autoOptimizeNode", "autoSyncOnChange", "syncUserEnv", "minimizeToTray"];
  var DEFAULT_BOOL = { autoOptimizeDaily: true, autoOptimizeNode: true, autoSyncOnChange: true, syncUserEnv: false, minimizeToTray: true };
  var CHANNELS = [
    { key: "dailyRouting", label: "日常代理", auto: "autoOptimizeDaily", icon: "globe" },
    { key: "aiRouting", label: "专属通道", auto: "autoOptimizeNode", icon: "sparkle" }
  ];
  var POLICY_FIELDS = [
    { key: "delayMinutes", label: "自动延迟检测周期", unit: "分钟", min: 1, max: 60, initial: 3 },
    { key: "optimizeMinutes", label: "智能优选周期", unit: "分钟", min: 1, max: 60, initial: 5 },
    { key: "retrySeconds", label: "故障重试间隔", unit: "秒", min: 5, max: 60, initial: 10 },
    { key: "cooldownMinutes", label: "节点切换冷却", unit: "分钟", min: 0, max: 30, initial: 3 },
    { key: "minGain", label: "最低评分提升", unit: "分", min: 0, max: 30, initial: 5 }
  ];
  var POLICY_KEYS = [];
  CHANNELS.forEach(function (channel) {
    POLICY_KEYS.push(channel.auto, channel.key + ".respectManual");
    POLICY_FIELDS.forEach(function (field) { POLICY_KEYS.push(channel.key + "." + field.key); });
  });
  POLICY_KEYS.forEach(function (key) { if (!KEYS.includes(key)) KEYS.push(key); });

  var URL_ERROR = "请输入 http 或 https 地址";
  var MB_ERROR = "请选择 5、10、25 MB 或无上限";

  function text(value) {
    return String(value == null ? "" : value).trim();
  }

  function flag(value, fallback) {
    if (value == null) return fallback;
    return !!value;
  }

  function normalizeMB(value) {
    if (value == null || value === "") return 10;
    var n = Number(value);
    if (!isFinite(n)) return NaN;
    if (n === 0) return 10;
    return n;
  }

  function draftFrom(config) {
    config = config || {};
    var draft = {
      delayTestURL: text(config.delayTestURL),
      speedTestURL: text(config.speedTestURL),
      speedTestMaxMB: normalizeMB(config.speedTestMaxMB),
      customCursorExe: text(config.customCursorExe),
      customAntigravityExe: text(config.customAntigravityExe),
      customCodexExe: text(config.customCodexExe)
    };
    for (var i = 0; i < BOOL_KEYS.length; i++) {
      var key = BOOL_KEYS[i];
      draft[key] = flag(config[key], DEFAULT_BOOL[key]);
    }
    // Flatten the draft for field-level dirty tracking and live merges.
    CHANNELS.forEach(function (channel) {
      var policy = config[channel.key] || {};
      function read(key) {
        var flat = channel.key + "." + key;
        return Object.prototype.hasOwnProperty.call(config, flat) ? config[flat] : policy[key];
      }
      draft[channel.key + ".respectManual"] = flag(read("respectManual"), true);
      POLICY_FIELDS.forEach(function (field) {
        var value = read(field.key);
        draft[channel.key + "." + field.key] = value == null ? field.initial : text(value) === "" ? "" : Number(value);
      });
    });
    return draft;
  }

  function sameValue(a, b) {
    return a === b || (typeof a === "number" && typeof b === "number" && isNaN(a) && isNaN(b));
  }

  function changedFields(saved, draft) {
    var before = draftFrom(saved);
    var after = draftFrom(draft);
    var out = {};
    for (var i = 0; i < KEYS.length; i++) {
      var key = KEYS[i];
      if (sameValue(before[key], after[key])) continue;
      var parts = key.split(".");
      if (parts.length === 1) out[key] = after[key];
      else {
        if (!out[parts[0]]) out[parts[0]] = {};
        out[parts[0]][parts[1]] = after[key];
      }
    }
    return out;
  }

  function sameDraft(a, b) {
    return Object.keys(changedFields(a, b)).length === 0;
  }

  function draftSignature(config) {
    var next = draftFrom(config);
    var parts = new Array(KEYS.length);
    for (var i = 0; i < KEYS.length; i++) parts[i] = String(next[KEYS[i]]);
    return parts.join("\u0001");
  }

  function mergeServer(baseline, draft, server) {
    var prev = draftFrom(baseline);
    var edited = draftFrom(draft);
    var incoming = draftFrom(server);
    var next = {};
    var untouched = [];
    for (var i = 0; i < KEYS.length; i++) {
      var key = KEYS[i];
      if (sameValue(prev[key], edited[key])) {
        next[key] = incoming[key];
        if (!sameValue(prev[key], incoming[key])) untouched.push(key);
      } else next[key] = edited[key];
    }
    return { baseline: incoming, draft: next, untouched: untouched };
  }

  function leaveDecision(input) {
    input = input || {};
    var target = input.target == null ? "" : String(input.target);
    if (input.force || !input.dirty) return { allow: true, target: target };
    return { allow: false, target: target };
  }

  function validURL(value) {
    var raw = text(value);
    if (!raw) return true;
    if (!/^https?:\/\/\S+$/i.test(raw)) return false;
    try {
      var url = new URL(raw);
      return url.protocol === "http:" || url.protocol === "https:";
    } catch (err) {
      return false;
    }
  }

  function validMB(value) {
    return value === -1 || value === 5 || value === 10 || value === 25;
  }

  function validate(draft) {
    var next = draftFrom(draft);
    var errors = {};
    for (var i = 0; i < URL_KEYS.length; i++) {
      var key = URL_KEYS[i];
      if (!validURL(next[key])) errors[key] = URL_ERROR;
    }
    if (!validMB(next.speedTestMaxMB)) errors.speedTestMaxMB = MB_ERROR;
    CHANNELS.forEach(function (channel) {
      POLICY_FIELDS.forEach(function (field) {
        var key = channel.key + "." + field.key;
        var value = next[key];
        if (!Number.isInteger(value) || value < field.min || value > field.max) {
          errors[key] = "请输入 " + field.min + "～" + field.max + " 的整数";
        }
      });
    });
    return { ok: Object.keys(errors).length === 0, errors: errors, draft: next };
  }

  function validatePorts(values) {
    var seen = {}, errors = {}, body = {};
    var keys = { mixed: "mixedPort", ai: "aiDedicatedPort", controller: "controllerPort", speed: "speedTestPort" };
    Object.keys(keys).forEach(function (key) {
      var raw = text(values[key]);
      var n = Number(raw);
      if (!/^\d{1,5}$/.test(raw) || n < 1 || n > 65535) {
        errors[key] = "请输入 1 到 65535 的整数";
      } else if (seen[n]) {
        errors[seen[n]] = errors[key] = "端口号不能重复";
      } else {
        seen[n] = key;
        body[keys[key]] = n;
      }
    });
    return { ok: Object.keys(errors).length === 0, errors: errors, body: body };
  }

  function pickPort(top, nested, fallback) {
    var n = Number(top);
    if (n > 0) return n;
    n = Number(nested);
    if (n > 0) return n;
    return fallback;
  }

  function portsFrom(core) {
    core = core || {};
    var settings = core.settings || {};
    return {
      mixed: pickPort(core.mixedPort, settings.mixedPort, 27890),
      controller: pickPort(core.controllerPort, settings.controllerPort, 27891),
      ai: pickPort(core.aiDedicatedPort, settings.aiDedicatedPort, 27892),
      speed: pickPort(core.speedTestPort, settings.speedTestPort, 27893)
    };
  }

  return {
    KEYS: KEYS,
    CHANNELS: CHANNELS,
    POLICY_FIELDS: POLICY_FIELDS,
    POLICY_KEYS: POLICY_KEYS,
    URL_ERROR: URL_ERROR,
    MB_ERROR: MB_ERROR,
    draftFrom: draftFrom,
    changedFields: changedFields,
    sameDraft: sameDraft,
    draftSignature: draftSignature,
    mergeServer: mergeServer,
    leaveDecision: leaveDecision,
    validate: validate,
    validatePorts: validatePorts,
    portsFrom: portsFrom
  };
});
