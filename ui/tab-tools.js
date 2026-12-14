(function () {
  "use strict";
  var L = window.PBTools;
  if (!L) throw new Error("ui/tools-logic.js must load before ui/tab-tools.js");

  var rootEl = null;
  var lastRouteSig = "";
  var routeQuery = "";
  var routeFilter = "all";
  var tunBusy = false;
  var section = "apps";
  var sites = [];
  var siteError = "";
  var siteGen = 0;
  var pinGen = 0;
  var hasTarget;
  var wasRunning = false;

  function checkTargets() {
    var gen = ++pinGen;
    hasTarget = null;
    var pins = appsList().concat(sites).some(function (rule) { return rule.policy === "node"; });
    if (!pins || !PB.state.core || !PB.state.core.running || PB.current() !== "tools") return;
    PB.api("GET","/api/routes/targets").then(function (data) {
      if (gen !== pinGen) return;
      var found = new Set((data.targets || []).map(function (t) { return t.provider + ":" + t.node; }));
      hasTarget = function (rule) { return found.has(rule.provider + ":" + rule.node); };
      show();
    }).catch(function () { /* Unreachable controller is not proof a pin was removed. */ });
  }

  function flagPin(rule) {
    if (!hasTarget || rule.policy !== "node" || !rule.enabled || hasTarget(rule)) return rule;
    return Object.assign({}, rule, { missing: true });
  }

  function loadSites() {
    var gen = ++siteGen;
    return PB.api("GET", "/api/routes/sites").then(function (data) {
      if (gen !== siteGen) return;
      sites = data.sites || [];
      siteError = "";
      checkTargets();
      show();
    }).catch(function (err) {
      if (gen !== siteGen) return;
      siteError = err.message;
      show();
    });
  }

  function switchSection(value) {
    section = value;
    PB.topbar({ actions: section === "sites" ? PB.policy.siteActions() : L.topbarHTML() });
    bindTop();
    show();
    if (section === "sites") loadSites();
  }

  function appsList() {
    return (PB.state && PB.state.appRoutes) || [];
  }

  function paintBadge() {
    var n = L.configuredCount(appsList()) + sites.filter(function (site) { return site.enabled; }).length;
    PB.setBadge("tools", n ? String(n) : "");
  }

  function show() {
    paintBadge();
    if (!rootEl || PB.current() !== "tools") return;
    var routeState = {
      apps: appsList().map(flagPin),
      sections: PB.policy ? PB.policy.sections(section) : "",
      tun: (PB.state && PB.state.tun) || {},
      query: routeQuery,
      filter: routeFilter,
      tunBusy: tunBusy
    };
    var visibleSites = sites.map(flagPin);
    var routeSig = L.routingSignature(routeState) + JSON.stringify([section, visibleSites, siteError, PB.state.core && PB.state.core.mode]);
    if (routeSig === lastRouteSig && rootEl.querySelector && rootEl.querySelector(".routes-page")) return;
    rootEl.innerHTML = section === "sites" ? PB.policy.sitesHTML(routeState.sections,visibleSites,siteError) : L.pageHTML([], routeState);
    lastRouteSig = routeSig;
    mountRouting();
  }

  function mountRouting() {
    if (!rootEl) return;
    var search = rootEl.querySelector("[data-act=route-search]");
    if (search) {
      var onInput = function () {
        routeQuery = search.value || "";
        var pos = search.selectionStart;
        show();
        var again = rootEl && rootEl.querySelector("[data-act=route-search]");
        if (!again) return;
        if (again.focus) again.focus();
        if (pos != null && again.setSelectionRange) again.setSelectionRange(pos, pos);
      };
      if (search.addEventListener) search.addEventListener("input", onInput);
      else search.oninput = onInput;
    }
    if (!PB.mountSeg) return;
    var sections = rootEl.querySelector("#route-sections");
    if (sections) PB.mountSeg(sections, switchSection);
    var filterSeg = rootEl.querySelector("#route-filter");
    if (filterSeg) {
      PB.mountSeg(filterSeg, function (value) {
        routeFilter = value || "all";
        show();
      });
    }
    var segs = rootEl.querySelectorAll(".route-row .seg");
    for (var i = 0; i < segs.length; i++) {
      (function (seg) {
        PB.mountSeg(seg, function (value) {
          saveRoute(appById(seg.getAttribute("data-app")), value);
        });
      })(segs[i]);
    }
  }

  function appById(id) {
    var apps = appsList();
    for (var i = 0; i < apps.length; i++) if (apps[i] && apps[i].id === id) return apps[i];
    return { id: id };
  }

  function saveRoute(app, policy) {
    if (!app || !app.id) return Promise.resolve();
    var prev = appsList().slice();
    PB.state.appRoutes = prev.map(function (item) {
      if (!item || item.id !== app.id) return item;
      return Object.assign({}, item, { policy: policy, enabled: policy !== "default" });
    });
    show();
    return PB.api("POST", "/api/apps/routes", L.routePayload(app, policy)).then(function () {
      return PB.api("GET", "/api/apps/discover");
    }).then(function (res) {
      if (res && res.apps) PB.state.appRoutes = res.apps;
      show();
    }).catch(function (err) {
      PB.state.appRoutes = prev;
      show();
      PB.toast((err && err.message) || "保存分流规则失败", { tone: "err" });
    });
  }

  function refreshApps(notify) {
    if (!PB.api) return Promise.resolve();
    var btn = typeof document !== "undefined" ? document.getElementById("rtRefresh") : null;
    if (btn) btn.disabled = true;
    return PB.api("GET", "/api/apps/discover").then(function (res) {
      PB.state.appRoutes = (res && res.apps) || [];
      checkTargets();
      show();
      if (notify) PB.toast("已刷新运行中的应用", { tone: "info" });
    }).catch(function (err) {
      if (notify) PB.toast((err && err.message) || "刷新进程失败", { tone: "err" });
    }).then(function () {
      var again = typeof document !== "undefined" ? document.getElementById("rtRefresh") : null;
      if (again) again.disabled = false;
    });
  }

  function loadRouting() {
    if (!PB.api) return;
    refreshApps(false);
    refreshTunState();
  }

  function syncAfterTun() {
    var tasks = [];
    if (PB.refreshCore) tasks.push(PB.refreshCore().catch(function () {}));
    if (PB.refreshSnapshot) tasks.push(PB.refreshSnapshot().catch(function () {}));
    return Promise.all(tasks);
  }

  function openManualAddSheet(hint) {
    if (!PB.openSheet) {
      PB.toast(hint || "请手动输入应用可执行文件路径", { tone: "info" });
      return;
    }
    var u = window.PBUtil;
    PB.openSheet({
      title: "手动添加应用",
      sub: "输入可执行文件完整路径，将默认加入专属通道",
      body: '<div class="form"><label class="fl">程序路径' +
        '<input class="field mono" id="rtManualPath" placeholder="例如 C:\\Program Files\\App\\App.exe">' +
        '<em class="err" id="rtManualErr" hidden></em></label></div>',
      actions: [{ label: "取消" }, { label: "添加", kind: "prominent", fn: function () {
        var input = document.getElementById("rtManualPath");
        var errEl = document.getElementById("rtManualErr");
        var raw = input ? String(input.value || "").trim() : "";
        if (!raw) {
          if (errEl) { errEl.textContent = "请输入程序路径"; errEl.hidden = false; }
          if (input) input.classList.add("invalid");
          return false;
        }
        return PB.api("POST", "/api/apps/routes", { exeName: raw, policy: "dedicated", enabled: true }).then(function () {
          PB.toast("已添加应用分流规则", { tone: "ok" });
          return refreshApps(false);
        });
      } }]
    });
    if (u) {
      var input = document.getElementById("rtManualPath");
      if (input && input.focus) input.focus();
    }
  }

  function addApp() {
    return PB.api("POST", "/api/apps/browse", {}).then(function (res) {
      if (res && res.manual) {
        openManualAddSheet(res.message);
        return null;
      }
      if (res && res.app) {
        return PB.api("POST", "/api/apps/routes", {
          id: res.app.id,
          name: res.app.name,
          exeName: res.app.exeName,
          appRoot: res.app.appRoot,
          matchMode: res.app.matchMode,
          policy: "dedicated",
          enabled: true
        }).then(function () {
          PB.toast("已添加 " + (res.app.name || res.app.exeName) + " 到专属通道", { tone: "ok" });
          return refreshApps(false);
        });
      }
      return null;
    }).catch(function (err) {
      PB.toast((err && err.message) || "添加应用失败", { tone: "err" });
    });
  }

  function refreshTunState() {
    return PB.api("GET", "/api/tun/status").then(function (res) {
      PB.state.tun = res || {};
      show();
    }).catch(function () {});
  }

  function setTunEnabled(next, stack) {
    tunBusy = true;
    show();
    return PB.api("POST", "/api/tun/set", { enabled: next, stack: stack || "mixed" }).then(function (res) {
      PB.state.tun = res || {};
      tunBusy = false;
      show();
      PB.toast(next ? (res.active === false ? "TUN 将在启动内核后生效" : "TUN 全协议接管已开启") : "已切换为免 TUN 精准模式", { tone: next ? "ok" : "info" });
      return syncAfterTun();
    }).catch(function (err) {
      tunBusy = false;
      show();
      PB.toast((err && err.message) || "TUN 切换失败", { tone: "err" });
      return Promise.all([syncAfterTun(), refreshTunState()]);
    });
  }

  function installTunService() {
    tunBusy = true;
    show();
    return PB.api("POST", "/api/tun/service/install", {}).then(function (res) {
      PB.state.tun = res || {};
      tunBusy = false;
      show();
      PB.toast("TUN 后台服务已安装", { tone: "ok" });
    }).catch(function (err) {
      tunBusy = false;
      show();
      PB.toast((err && err.message) || "安装 TUN 服务失败", { tone: "err" });
    });
  }

  function uninstallTunService() {
    var run = function () {
      tunBusy = true;
      show();
      return PB.api("POST", "/api/tun/service/uninstall", {}).then(function (res) {
        PB.state.tun = res || {};
        tunBusy = false;
        show();
        PB.toast("TUN 后台服务已卸载", { tone: "info" });
        return syncAfterTun();
      }).catch(function (err) {
        tunBusy = false;
        show();
        PB.toast((err && err.message) || "卸载 TUN 服务失败", { tone: "err" });
        return Promise.all([syncAfterTun(), refreshTunState()]);
      });
    };
    if (!PB.confirmSheet) return run();
    PB.confirmSheet({
      title: "卸载 TUN 后台服务？",
      danger: true,
      okLabel: "卸载服务",
      body: "将关闭 TUN 模式并移除本机常驻服务。之后如需使用 TUN，可再次一键安装。",
      onOk: run
    });
  }

  function onClick(event) {
    var actEl = event.target && event.target.closest ? event.target.closest("[data-act]") : null;
    if (!actEl || actEl.disabled) return;
    var act = actEl.getAttribute("data-act");
    if (act === "pin-node") {
      PB.policy.pin(appById(actEl.getAttribute("data-app")), function () { refreshApps(false); });
      return;
    }
    if (act.indexOf("site-") === 0) {
      PB.policy.siteAction(act, sites[Number(actEl.getAttribute("data-index"))], loadSites);
      return;
    }
    if (act === "tun-toggle") {
      if (tunBusy) return;
      var tun = (PB.state && PB.state.tun) || {};
      if (!tun.serviceInstalled && !tun.enabled) {
        PB.confirmSheet({
          title: "安装并开启 TUN 服务？",
          okLabel: "安装并开启",
          body: "首次开启 TUN 需要一次系统授权来安装轻量后台服务，之后随时开关不再重复弹窗。",
          onOk: function () {
            tunBusy = true;
            show();
            return PB.api("POST", "/api/tun/service/install", {}).then(function () {
              return PB.api("POST", "/api/tun/set", { enabled: true, stack: tun.stack || "mixed" });
            }).then(function (res) {
              PB.state.tun = res || {};
              tunBusy = false;
              show();
              PB.toast(res.active === false ? "TUN 将在启动内核后生效" : "TUN 全协议接管已开启", { tone: "ok" });
              return syncAfterTun();
            }).catch(function (err) {
              tunBusy = false;
              show();
              refreshTunState();
              syncAfterTun();
              throw err;
            });
          }
        });
        return;
      }
      setTunEnabled(!tun.enabled, tun.stack || "mixed");
      return;
    }
    if (act === "tun-install") {
      if (!tunBusy) installTunService();
      return;
    }
    if (act === "tun-uninstall") {
      if (!tunBusy) uninstallTunService();
      return;
    }
    if (act === "route-clear") {
      routeQuery = "";
      show();
      var again = rootEl && rootEl.querySelector("[data-act=route-search]");
      if (again && again.focus) again.focus();
      return;
    }
    if (act === "route-reset-filter") {
      routeQuery = "";
      routeFilter = "all";
      show();
      return;
    }
    if (act === "route-refresh") {
      refreshApps(true);
      return;
    }
    if (act === "route-add") {
      addApp();
      return;
    }
    if (act === "remove-route") {
      saveRoute(appById(actEl.getAttribute("data-app")), "default");
    }
  }

  function bindTop() {
    var bar = document.getElementById("tbActions");
    if (!bar) return;
    bar.onclick = function (event) {
      var node = event.target && event.target.closest ? event.target : null;
      if (!node || !node.closest) return;
      if (node.closest("#siteAdd")) PB.policy.editSite(null,"",loadSites);
      else if (node.closest("#rtRefresh")) refreshApps(true);
      else if (node.closest("#rtAdd")) addApp();
    };
  }

  PB.registerTab("tools", {
    enter: function (root) {
      rootEl = root;
      root.onclick = onClick;
      switchSection(section);
      loadRouting();
    },
    onSSE: function (msg) {
      if (!msg || PB.current() !== "tools") return;
      if (msg.type === "subs") checkTargets();
      if (msg.type === "sync") {
        loadRouting();
        if (section === "sites") loadSites();
      }
      if (msg.type === "core" && msg.core && /^(running|stopped|error)$/.test(msg.core.phase)) refreshTunState();
    },
    onCore: function (core) {
      var running = !!(core && core.running);
      if (wasRunning !== running) checkTargets();
      wasRunning = running;
      show();
    }
  });

  if (PB.on) PB.on("sitesChanged", loadSites);
  if (typeof document !== "undefined" && document.addEventListener) {
    document.addEventListener("DOMContentLoaded", function () {
      if (PB.api) {
        loadSites();
        PB.api("GET", "/api/apps/discover").then(function (res) {
          PB.state.appRoutes = (res && res.apps) || [];
          paintBadge();
        }).catch(function () {});
      }
    });
  }
})();
