(function (root, factory) {
  "use strict";
  var api = factory();
  if (typeof module !== "undefined" && module && module.exports) module.exports = api;
  if (root) root.PBTools = api;
})(typeof window !== "undefined" ? window : globalThis, function () {
  "use strict";

  var ORDER = ["cursor", "antigravity", "claude_code", "codex"];
  var BRANDS = {
    cursor: { name: "Cursor", desc: "AI 代码编辑器", glyph: "C", bg: "linear-gradient(145deg,#3a3a3c,#0b0b0d)", kind: "ide" },
    antigravity: { name: "Antigravity", desc: "Google AI 开发环境", glyph: "A", bg: "linear-gradient(145deg,#6b95ff,#2f5bea)", kind: "ide" },
    claude_code: { name: "Claude Code", desc: "Anthropic 终端编程助手", glyph: "\u2733", bg: "linear-gradient(145deg,#ea946a,#c4623a)", kind: "cli" },
    codex: { name: "Codex", desc: "OpenAI 编程智能体 CLI", glyph: "\u203a_", bg: "linear-gradient(145deg,#1fbf8f,#0d8a66)", kind: "cli" }
  };
  var PALETTE = ["#2c7a52", "#0090ff", "#6b5cff", "#d4537e", "#e07a2f", "#0d8a66", "#5856d6", "#7a5af8", "#c4623a", "#1f6feb"];
  var DISABLED = "未开启托管（保持应用默认设置）";
  var POLICIES = [
    ["default", "默认"],
    ["dedicated", "专属"],
    ["proxy", "代理"],
    ["direct", "直连"]
  ];

  function util() {
    var u = globalThis.PBUtil;
    if (!u) throw new Error("ui/util.js must load before tools-logic.js");
    return u;
  }

  function portNumber(port) {
    if (typeof port === "number" && Number.isInteger(port) && port >= 1 && port <= 65535) return port;
    if (typeof port === "string" && /^\d{1,5}$/.test(port)) {
      var n = Number(port);
      if (n >= 1 && n <= 65535) return n;
    }
    return 0;
  }

  function envSnippet(port, platform) {
    var n = portNumber(port);
    if (!n) return "";
    var proxy = "http://127.0.0.1:" + n;
    var host = globalThis.PBUtil;
    var os = host && host.platformOS ? host.platformOS(platform) : "windows";
    if (os === "windows") {
      return '$env:HTTP_PROXY="' + proxy + '"; $env:HTTPS_PROXY="' + proxy + '"; $env:NO_PROXY="localhost,127.0.0.1"';
    }
    return 'export HTTP_PROXY="' + proxy + '" HTTPS_PROXY="' + proxy + '" NO_PROXY="localhost,127.0.0.1"';
  }

  function appColor(seed) {
    var text = String(seed == null ? "" : seed);
    var hash = 2166136261;
    for (var i = 0; i < text.length; i++) {
      hash ^= text.charCodeAt(i);
      hash = Math.imul(hash, 16777619);
    }
    var color = PALETTE[(hash >>> 0) % PALETTE.length];
    return /^#[0-9a-f]{6}$/.test(color) ? color : PALETTE[0];
  }

  function appInitials(name) {
    var text = String(name == null ? "" : name).trim();
    if (!text) return "?";
    var parts = text.split(/[\s._-]+/).filter(Boolean);
    if (parts.length >= 2 && /^[A-Za-z0-9]/.test(parts[0]) && /^[A-Za-z0-9]/.test(parts[1])) {
      return (Array.from(parts[0])[0] + Array.from(parts[1])[0]).toUpperCase();
    }
    return Array.from(text).slice(0, 2).join("").toUpperCase();
  }

  function normalizeTarget(id, found) {
    found = found || {};
    var brand = BRANDS[id];
    return {
      id: id,
      name: found.name || brand.name,
      desc: brand.desc,
      glyph: brand.glyph,
      bg: brand.bg,
      kind: brand.kind,
      enabledByUser: !!found.enabledByUser,
      running: !!found.running,
      installed: !!found.installed,
      http2Disabled: !!found.http2Disabled,
      terminalEnvConfigured: !!found.terminalEnvConfigured,
      settingsPath: found.settingsPath == null ? "" : String(found.settingsPath),
      statusText: found.statusText == null ? "" : String(found.statusText)
    };
  }

  function orderedTargets(targets) {
    var byId = Object.create(null);
    (targets || []).forEach(function (target) {
      if (target && ORDER.indexOf(target.id) >= 0) byId[target.id] = target;
    });
    return ORDER.map(function (id) {
      return normalizeTarget(id, byId[id] || {});
    });
  }

  function applyEnabled(targets, id, enabled) {
    return orderedTargets(targets).map(function (target) {
      if (target.id !== id) return target;
      return Object.assign({}, target, { enabledByUser: !!enabled });
    });
  }

  function enabledCount(targets) {
    var n = 0;
    orderedTargets(targets).forEach(function (target) {
      if (target.enabledByUser) n += 1;
    });
    return n;
  }

  function configuredCount(apps) {
    var n = 0;
    (apps || []).forEach(function (app) {
      if (app && app.policy && app.policy !== "default") n += 1;
    });
    return n;
  }

  function chips(target, port) {
    if (!target || !target.enabledByUser) return [];
    var n = portNumber(port);
    var list = [{ tone: "indigo", text: n ? "AI 通道 :" + n : "AI 通道" }];
    if (target.http2Disabled) list.push({ tone: "green", text: "HTTP/2 已禁用" });
    if (target.terminalEnvConfigured) list.push({ tone: "green", text: "环境变量已写入" });
    var status = String(target.statusText || "").trim();
    if (status) list.push({ tone: "", text: status });
    return list;
  }

  function cardHTML(target, port, busyId) {
    var u = util();
    var on = !!target.enabledByUser;
    var path = target.settingsPath || "";
    var busy = busyId === target.id;
    var stateHTML = on
      ? chips(target, port).map(function (chip) {
        var cls = chip.tone ? " " + u.safeClass(chip.tone) : "";
        return '<span class="pill' + cls + '">' + u.esc(chip.text) + "</span>";
      }).join("")
      : '<span class="caption">' + DISABLED + "</span>";
    var envBtn = target.kind === "cli"
      ? '<button type="button" class="btn sm plain" data-act="env">' + u.ic("terminal") + "复制终端环境变量</button>"
      : "";
    return '<article class="card tool' + (on ? "" : " off") + '" data-tid="' + u.esc(target.id) + '">' +
      '<div class="tool-top">' +
        '<span class="app-ic" style="background:' + target.bg + '">' + u.esc(target.glyph) + "</span>" +
        '<div class="row-main"><div class="tool-name"><span class="card-t">' + u.esc(target.name) + "</span></div>" +
        '<div class="caption"><span class="run-dot' + (target.running ? "" : " off") + '"></span>' +
          (target.running ? "运行中" : "未运行") + " · " + u.esc(target.desc) + "</div></div>" +
        u.sw(on, 'data-act="toggle" aria-label="' + u.esc("托管 " + target.name) + '"', busy) +
      "</div>" +
      '<div class="tool-state">' + stateHTML + "</div>" +
      '<div class="path"><span class="mono ellipsis" title="' + u.esc(path) + '">' + (path ? u.esc(path) : "未找到配置路径") + "</span>" +
        '<button type="button" class="ibtn" data-act="copy" title="复制路径" aria-label="复制路径">' + u.ic("copy") + "</button>" +
        '<button type="button" class="ibtn" data-act="dir" title="打开所在目录" aria-label="打开所在目录">' + u.ic("folder") + "</button></div>" +
      '<div class="tool-acts">' +
        '<button type="button" class="btn sm' + (on ? " prominent" : "") + '" data-act="launch">' + u.ic("play") + (target.running ? "重启" : "代理启动") + "</button>" +
        '<button type="button" class="btn sm plain" data-act="shortcut">' + u.ic("desktop") + "创建桌面快捷方式</button>" +
        envBtn +
      "</div></article>";
  }

  function targetSignature(target, port, busyId) {
    var id = target && ORDER.indexOf(target.id) >= 0 ? target.id : "";
    var view = id ? normalizeTarget(id, target) : {
      id: "",
      enabledByUser: false,
      running: false,
      installed: false,
      http2Disabled: false,
      terminalEnvConfigured: false,
      settingsPath: "",
      statusText: ""
    };
    return [
      view.id, view.enabledByUser ? 1 : 0, view.running ? 1 : 0, view.installed ? 1 : 0,
      view.http2Disabled ? 1 : 0, view.terminalEnvConfigured ? 1 : 0, view.settingsPath,
      view.statusText, busyId === view.id ? 1 : 0, portNumber(port)
    ].join("\u0001");
  }

  function toolsSignature(targets, port, busyId) {
    return orderedTargets(targets).map(function (target) {
      return targetSignature(target, port, busyId);
    }).join("\u0002");
  }

  function diffTargets(prev, next, prevPort, nextPort, prevBusyId, nextBusyId) {
    var before = orderedTargets(prev);
    var after = orderedTargets(next);
    var changed = [];
    for (var i = 0; i < after.length; i++) {
      if (targetSignature(before[i], prevPort, prevBusyId) !== targetSignature(after[i], nextPort, nextBusyId)) {
        changed.push(after[i].id);
      }
    }
    return changed;
  }

  function filterApps(apps, query, mode) {
    var q = String(query || "").trim().toLowerCase();
    return (apps || []).filter(function (app) {
      if (!app) return false;
      if (mode === "configured" && (!app.policy || app.policy === "default")) return false;
      if (mode === "running" && !app.running) return false;
      if (!q) return true;
      return String(app.name || "").toLowerCase().indexOf(q) >= 0 ||
        String(app.exeName || "").toLowerCase().indexOf(q) >= 0 ||
        String(app.node || "").toLowerCase().indexOf(q) >= 0 ||
        String(app.appRoot || "").toLowerCase().indexOf(q) >= 0;
    });
  }

  function tunHeroHTML(tun, busy) {
    var u = util();
    tun = tun || {};
    var on = !!tun.enabled;
    var installed = !!tun.serviceInstalled;
    var running = !!tun.serviceRunning;
    var stack = tun.stack || "mixed";
    var pending = on && tun.active === false;
    var title = pending ? "TUN 尚未运行" : (on ? "TUN 全协议接管" : "免 TUN 精准模式");
    var pillCls = !installed ? "" : (running ? " green" : " blue");
    var pillText = !installed ? "服务未安装" : (running ? "服务运行中" : "已授权");
    var desc = pending ? "请确认服务已授权并启动内核，TUN 才能接管流量" : on
      ? "虚拟网卡已接管流量（" + stack + " 协议栈），不走系统代理的应用也会按下方规则分流"
      : (installed
        ? "后台服务已就绪，开启后可将所有应用（含 CLI、IDE 与 UDP 流量）纳入按应用分流"
        : "首次开启 TUN 需一次系统授权安装后台服务，此后随时开关不再重复弹窗");
    var svcBtn = installed
      ? '<button type="button" class="btn sm plain" data-act="tun-uninstall"' + (busy ? " disabled" : "") + ">卸载服务</button>"
      : '<button type="button" class="btn sm" data-act="tun-install"' + (busy ? " disabled" : "") + ">安装服务</button>";
    return '<section class="card tun-hero' + (on ? " on" : "") + '">' +
      '<div class="tun-orb" aria-hidden="true">' + u.ic("shield", "lg") + "</div>" +
      '<div class="tun-info">' +
        '<div class="tun-head"><span class="card-t">' + u.esc(title) + '</span>' +
          '<span class="pill' + pillCls + '">' + u.esc(pillText) + "</span></div>" +
        '<p class="caption tun-desc">' + u.esc(desc) + "</p>" +
      "</div>" +
      '<div class="tun-acts">' + svcBtn +
        u.sw(on, 'data-act="tun-toggle" aria-label="开启 TUN"', !!busy) +
      "</div></section>";
  }

  function routeRowHTML(app) {
    var u = util();
    var policy = app.policy || "default";
    var name = app.name || app.exeName || app.id;
    var where = app.matchMode === "name" ? (app.exeName || app.appRoot || "") : (app.appRoot || app.exeName || "");
    var countText = app.running ? ("运行中" + (app.processCount > 1 ? " · " + app.processCount + " 进程" : "")) : "未运行";
    var configured = policy !== "default";
    var canRemove = configured || !app.running;
    var segs = u.segHTML("route-" + app.id, POLICIES.map(function (item) {
      return { v: item[0], html: u.esc(item[1]) };
    }), policy, "sm route-seg").replace("<div ", '<div data-app="' + u.esc(app.id) + '" ');
    var pinned = policy === "node";
    var pin = '<button type="button" class="btn sm pin-action' + (pinned ? ' pinned' : '') + '" data-act="pin-node" data-app="' + u.esc(app.id) + '" title="' +
      u.esc(pinned ? "更换节点 · " + app.node : "为这个应用指定独立节点") + '">' + u.ic("link") +
      '<span class="ellipsis">' + (pinned ? u.nodeLabel(app.node) : "指定节点") + '</span></button>';
    var avColor = appColor(app.id || name);
    var delTitle = app.running ? "恢复默认" : "移除规则";
    var delBtn = '<button type="button" class="ibtn route-del' + (canRemove ? "" : " ghost") + '" data-act="remove-route" data-app="' + u.esc(app.id) + '"' +
      (canRemove ? ' title="' + delTitle + '" aria-label="' + delTitle + '"' : ' tabindex="-1" aria-hidden="true" disabled') + ">" +
      u.ic("x") + "</button>";
    return '<div class="row has-ic route-row' + (configured ? " is-cfg" : "") + '" data-app="' + u.esc(app.id) + '" data-policy="' + u.esc(policy) + '">' +
      '<span class="app-av" style="--c:' + avColor + '" aria-hidden="true">' + u.esc(appInitials(name)) + "</span>" +
      '<div class="row-main">' +
        '<div class="route-name"><span class="row-title ellipsis">' + u.esc(name) + "</span>" +
          (app.missing ? '<span class="row-err">节点缺失，连接被阻止</span>' : !app.running ? '<span class="tag">离线规则</span>' : "") + "</div>" +
        '<div class="caption ellipsis" title="' + u.esc(where) + '"><span class="run-dot' + (app.running ? "" : " off") + '"></span>' +
          u.esc(countText) + (where ? ' · <span class="mono">' + u.esc(where) + "</span>" : "") + "</div>" +
      "</div>" +
      '<div class="route-ctrl">' + segs + pin + delBtn + "</div></div>";
  }

  function emptyRoutesHTML(hasFilter) {
    var u = util();
    if (hasFilter) {
      return '<div class="empty"><div class="empty-ic">' + u.ic("search") + "</div>" +
        '<div class="empty-t">没有匹配的应用</div>' +
        '<p class="caption">换个关键词或切换筛选标签试试</p>' +
        '<button type="button" class="btn sm" data-act="route-reset-filter">显示全部应用</button></div>';
    }
    return '<div class="empty"><div class="empty-ic">' + u.ic("route") + "</div>" +
      '<div class="empty-t">暂未发现运行中的用户应用</div>' +
      '<p class="caption">打开应用后点击右上角「刷新进程」，或手动选择程序添加到分流列表</p>' +
      '<button type="button" class="btn sm prominent" data-act="route-add">' + u.ic("plus") + "添加应用</button></div>";
  }

  function routingHTML(state) {
    var u = util();
    state = state || {};
    var allApps = state.apps || [];
    var query = String(state.query || "");
    var filter = state.filter === "configured" || state.filter === "running" ? state.filter : "all";
    var filterSeg = u.segHTML("route-filter", [
      { v: "all", html: "全部" },
      { v: "configured", html: "已配置" },
      { v: "running", html: "运行中" }
    ], filter, "sm");
    var apps = filterApps(allApps, query, filter);
    var cfgN = configuredCount(allApps);
    var countHTML = cfgN
      ? '已配置 <b>' + cfgN + '</b> · 显示 <b>' + apps.length + "</b> / " + allApps.length
      : "共 <b>" + apps.length + "</b> 个应用";
    var clearBtn = query
      ? '<button type="button" class="clear" data-act="route-clear" aria-label="清空搜索">' + u.ic("x") + "</button>"
      : "";
    var listHTML = apps.length
      ? '<div class="list route-list">' + apps.map(routeRowHTML).join("") + "</div>"
      : emptyRoutesHTML(!!query.trim() || filter !== "all");
    return '<div class="routes-page">' +
      tunHeroHTML(state.tun, !!state.tunBusy) +
      (state.sections || "") +
      '<div class="route-bar">' +
        '<label class="search">' + u.ic("search") +
          '<input class="field" data-act="route-search" placeholder="搜索应用名称或路径" value="' + u.esc(query) + '">' +
          clearBtn + "</label>" +
        filterSeg +
        '<span class="count">' + countHTML + "</span>" +
      "</div>" +
      listHTML +
    "</div>";
  }

  function pageHTML(targets, state) {
    state = state || {};
    if (state.legacyOnly) {
      var view = state.pending ? applyEnabled(targets, state.pending.id, state.pending.enabled) : orderedTargets(targets);
      return '<div class="tools">' + view.map(function (target) {
        return cardHTML(target, state.port, state.busyId);
      }).join("") + "</div>";
    }
    return routingHTML(state);
  }

  function routingSignature(state) {
    state = state || {};
    var tun = state.tun || {};
    var apps = (state.apps || []).map(function (app) {
      return [
        app && app.id, app && app.name, app && app.exeName, app && app.appRoot,
        app && app.matchMode, app && app.policy, app && app.missing, app && app.node, app && app.provider, app && app.enabled ? 1 : 0,
        app && app.running ? 1 : 0, (app && app.processCount) || 0
      ].join("\u0001");
    }).join("\u0002");
    return [
      state.query || "", state.filter || "all", state.tunBusy ? 1 : 0,
      tun.enabled ? 1 : 0, tun.serviceInstalled ? 1 : 0, tun.serviceRunning ? 1 : 0,
      tun.active === false ? 0 : 1, tun.stack || "", tun.message || "", apps
    ].join("\u0003");
  }

  function routePayload(app, policy) {
    app = app || {};
    var mode = app.matchMode || (app.appRoot ? "dir" : "name");
    return {
      id: app.id || "",
      name: app.name || "",
      exeName: app.exeName || "",
      appRoot: app.appRoot || "",
      matchMode: mode,
      policy: policy,
      enabled: policy !== "default"
    };
  }

  function topbarHTML() {
    var u = util();
    return '<button type="button" class="btn sm cl" id="rtRefresh" title="刷新进程">' + u.ic("refresh") + '<span class="lbl">刷新进程</span></button>' +
      '<button type="button" class="btn sm prominent" id="rtAdd">' + u.ic("plus") + "添加应用</button>";
  }

  return {
    ORDER: ORDER,
    DISABLED: DISABLED,
    POLICIES: POLICIES,
    portNumber: portNumber,
    envSnippet: envSnippet,
    appColor: appColor,
    appInitials: appInitials,
    orderedTargets: orderedTargets,
    applyEnabled: applyEnabled,
    enabledCount: enabledCount,
    configuredCount: configuredCount,
    chips: chips,
    pageHTML: pageHTML,
    routingHTML: routingHTML,
    cardHTML: cardHTML,
    filterApps: filterApps,
    routingSignature: routingSignature,
    routePayload: routePayload,
    toolsSignature: toolsSignature,
    diffTargets: diffTargets,
    topbarHTML: topbarHTML
  };
});
