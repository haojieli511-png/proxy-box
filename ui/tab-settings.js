(function () {
  "use strict";

  var L = globalThis.PBSettings;
  if (!L || typeof PB === "undefined" || typeof PB.registerTab !== "function") return;

  var root = null;
  var baseline = L.draftFrom({});
  var draft = L.draftFrom({});
  var nums = {};
  var fields = {};
  var errors = {};
  var saveBar = null;
  var saveText = null;
  var saveBtn = null;
  var mbSeg = null;
  var composing = false;
  var renderedSig = "";

  var PORTS = [
    ["mixed", "日常代理端口", "系统代理与浏览器使用", "globe", "var(--blue)"],
    ["ai", "专属通道端口", "专属应用与独立代理端口", "route", "var(--indigo)"],
    ["controller", "控制 API 端口", "external-controller，仅本机访问", "cpu", "#8e8e93"],
    ["speed", "测速端口", "测网速时独占，避免干扰正常流量", "gauge", "var(--blue)"]
  ];
  var PREFS = [
    ["autoSyncOnChange", "节点变更时自动同步 AI 工具", "已托管的应用无需手动点同步"],
    ["syncUserEnv", "写入 Windows 用户环境变量", "让新打开的终端默认走专属通道"],
    ["minimizeToTray", "关闭窗口时最小化到托盘", "内核保持在后台运行"]
  ];

  function pushChild(args, child) {
    if (Array.isArray(child)) {
      for (var i = 0; i < child.length; i++) pushChild(args, child[i]);
      return;
    }
    args.push(child);
  }

  function h(tag, props) {
    var args = [tag, props || {}];
    for (var i = 2; i < arguments.length; i++) pushChild(args, arguments[i]);
    return PB.el.apply(null, args);
  }

  function clear(node) {
    if (!node) return;
    if (typeof node.replaceChildren === "function") node.replaceChildren();
    else if (node.children) node.children.length = 0;
  }

  function add(parent) {
    for (var i = 1; i < arguments.length; i++) {
      var child = arguments[i];
      if (!child) continue;
      if (Array.isArray(child)) add.apply(null, [parent].concat(child));
      else parent.appendChild(child);
    }
    return parent;
  }

  function labelOf(kind) {
    var U = globalThis.PBUtil;
    var platform = PB.state && PB.state.platform;
    if (!U) {
      if (kind === "import") return "导入 mihomo.exe / .zip";
      if (kind === "env") return "写入 Windows 用户环境变量";
      return "";
    }
    if (kind === "import") return U.coreImportLabel(platform);
    if (kind === "env") return U.syncEnvLabel(platform);
    return "";
  }

  function icon(name, color) {
    var node = h("span", { class: "row-ic", attrs: { style: "--c:" + color } });
    if (typeof PB.ic === "function") node.innerHTML = PB.ic(name);
    return node;
  }

  function configNow() {
    var snap = PB.state && PB.state.snapshot;
    return (snap && snap.appConfig) || {};
  }

  function resetDraft() {
    baseline = L.draftFrom(configNow());
    draft = L.draftFrom(configNow());
  }

  function isDirty() {
    return !L.sameDraft(baseline, draft);
  }

  function coreInfo() {
    var snap = (PB.state && PB.state.snapshot) || {};
    var client = snap.activeClient || {};
    var status = (PB.state && PB.state.core) || {};
    return {
      path: client.exePath || "",
      dir: client.configDir || "",
      version: status.version || ""
    };
  }

  function toast(msg, tone) {
    if (typeof PB.toast === "function") PB.toast(msg, tone ? { tone: tone } : undefined);
  }

  function bindField(input, key) {
    function apply(value) {
      draft[key] = value;
      refreshBar();
    }
    if (typeof PB.onInput === "function") PB.onInput(input, apply, 0);
    else if (input && typeof input.addEventListener === "function") {
      input.addEventListener("input", function () { apply(input.value); });
    }
  }

  function bindSeg(seg, handler) {
    if (seg && typeof PB.mountSeg === "function") PB.mountSeg(seg, handler);
  }

  function seg(id, options, active, cls) {
    var args = ["div", { class: "seg " + cls, attrs: { id: id, role: "radiogroup" } }, h("span", { class: "seg-thumb", attrs: { "aria-hidden": "true" } })];
    options.forEach(function (opt) {
      var on = String(opt.v) === String(active);
      args.push(h("button", {
        class: "seg-btn" + (on ? " is-active" : ""),
        text: opt.label,
        attrs: { "data-v": String(opt.v), role: "radio", "aria-checked": on ? "true" : "false" }
      }));
    });
    return h.apply(null, args);
  }

  function markField(input, message) {
    if (!input) return;
    var name = String(input.className || "").replace(/\binvalid\b/g, "").replace(/\s+/g, " ").trim();
    input.className = message ? (name + " invalid").trim() : name;
    if (input._err) input._err.textContent = message || "";
  }

  function paintErrors(result) {
    errors = (result && result.errors) || {};
    markField(fields.delayTestURL, errors.delayTestURL || "");
    markField(fields.speedTestURL, errors.speedTestURL || "");
    if (fields.maxErr) fields.maxErr.textContent = errors.speedTestMaxMB || "";
    L.POLICY_KEYS.forEach(function (key) {
      var field = fields[key];
      if (!field || !field._err) return;
      markField(field, errors[key] || "");
      field.setAttribute("aria-invalid", errors[key] ? "true" : "false");
      field._less.disabled = Number(draft[key]) <= field._limits.min;
      field._more.disabled = Number(draft[key]) >= field._limits.max;
    });
  }

  function refreshBar() {
    var result = L.validate(draft);
    var dirty = isDirty();
    if (saveBar) saveBar.className = "savebar" + (dirty ? " show" : "");
    if (saveText) saveText.textContent = result.ok ? "有未保存的更改" : "有设置需要修正";
    if (saveBtn) saveBtn.disabled = !dirty || !result.ok;
    paintErrors(result);
  }

  function paintPorts(status) {
    var ports = L.portsFrom(status || (PB.state && PB.state.core));
    Object.keys(nums).forEach(function (key) {
      if (nums[key]) nums[key].textContent = String(ports[key]);
    });
  }

  function editPorts(focusKey) {
    var status = PB.state.core || {};
    var ports = L.portsFrom(status);
    var defaults = L.portsFrom({});
    var inputs = {}, busy = false;
    function check() {
      var values = {};
      PORTS.forEach(function (item) { values[item[0]] = inputs[item[0]].value; });
      var result = L.validatePorts(values);
      PORTS.forEach(function (item) {
        var key = item[0], input = inputs[key];
        input.classList.toggle("invalid", !!result.errors[key]);
        input.setAttribute("aria-invalid", result.errors[key] ? "true" : "false");
        input.nextElementSibling.textContent = result.errors[key] || "";
      });
      return result;
    }
    PB.openSheet({
      title: "修改端口",
      sub: status.running ? "应用后将自动重启内核，现有连接和测速会中断。" : "保存后，下次启动内核时使用新端口。",
      body: '<div class="port-grid">' + PORTS.map(function (item) {
        var key = item[0];
        return '<label class="fl">' + item[1] +
          '<input class="field mono" type="text" inputmode="numeric" autocomplete="off" id="port-' + key +
          '" value="' + ports[key] + '" aria-describedby="error-' + key + '"' +
          (key === (focusKey || "mixed") ? " autofocus" : "") +
          '><span id="error-' + key + '" class="row-err"></span></label>';
      }).join("") + '</div><p class="caption port-note">端口不可重复。系统代理和托管应用会同步更新，手动配置的客户端需要自行修改。</p>' +
        '<div class="row-err" role="alert" id="port-error"></div>',
      onMount: function (card) {
        PORTS.forEach(function (item) {
          var input = inputs[item[0]] = card.querySelector("#port-" + item[0]);
          input.oninput = function () {
            card.querySelector("#port-error").textContent = "";
            check();
          };
          input.onfocus = function () { input.select(); };
        });
      },
      actions: [
        { label: "恢复默认", kind: "plain", fn: function (btn, card) {
          if (busy) return false;
          PORTS.forEach(function (item) { inputs[item[0]].value = defaults[item[0]]; });
          card.querySelector("#port-error").textContent = "";
          check();
          return false;
        } },
        { label: "取消" },
        { label: status.running ? "应用并重启" : "保存端口", kind: "prominent", fn: function (btn, card) {
          var result = check();
          if (!result.ok || busy) return false;
          var changed = PORTS.some(function (item) { return Number(inputs[item[0]].value) !== ports[item[0]]; });
          if (!changed) return true;
          busy = true;
          var oldLabel = btn.textContent;
          btn.textContent = "应用中…";
          var error = card.querySelector("#port-error");
          var controls = card.querySelectorAll("input, button:not(.prominent)");
          controls.forEach(function (el) { el.disabled = true; });
          return PB.api("POST", "/api/core/ports", result.body).then(function (response) {
            paintPorts(response);
            toast(response.running ? "端口已更新，内核已重启" : "端口已保存");
            return true;
          }).catch(function (err) {
            error.textContent = err.message || "修改端口失败";
            if (!btn.isConnected) toast(error.textContent, "err");
            return false;
          }).finally(function () {
            busy = false;
            btn.textContent = oldLabel;
            controls.forEach(function (el) { el.disabled = false; });
            PB.refreshCore().catch(function () {});
            PB.refreshSnapshot().catch(function () {});
          });
        } }
      ]
    });
  }

  function fieldRow(title, input, hint) {
    var err = h("div", { class: "row-err", text: "" });
    input._err = err;
    return h("div", { class: "row stack" },
      h("div", { class: "row-title", text: title }),
      input,
      err,
      hint ? h("div", { class: "row-sub", text: hint }) : null
    );
  }

  function settingsGroup(title, list, note, action) {
    return h("section", { class: "settings-group" },
      h("h3", { class: "group-t" }, h("span", { text: title }), action || null), list, note || null
    );
  }

  function settingSwitch(key, title) {
    var button = h("button", {
      class: "sw",
      attrs: { role: "switch", "aria-checked": String(!!draft[key]), "aria-label": title },
      on: { click: function () {
        draft[key] = !draft[key];
        button.setAttribute("aria-checked", String(draft[key]));
        refreshBar();
      } }
    });
    fields[key] = button;
    return button;
  }

  function policyInput(channel, spec) {
    var key = channel.key + "." + spec.key;
    var title = channel.label + " · " + spec.label;
    var err = h("div", { class: "row-err", attrs: { id: key + "-err" } });
    var input = h("input", {
      class: "field",
      attrs: { type: "number", inputmode: "numeric", min: spec.min, max: spec.max, step: 1,
        value: draft[key], "aria-label": title, "aria-describedby": key + "-err" }
    });
    function stepper(delta) {
      return h("button", {
        class: "step", text: delta < 0 ? "−" : "+",
        attrs: { "aria-label": (delta < 0 ? "减少" : "增加") + title },
        on: { click: function () {
          var n = Number(input.value);
          if (input.value === "" || !Number.isFinite(n)) n = spec.initial;
          draft[key] = Math.min(spec.max, Math.max(spec.min, Math.round(n) + delta));
          input.value = String(draft[key]);
          refreshBar();
        } }
      });
    }
    fields[key] = input;
    input._err = err;
    input._limits = spec;
    input._less = stepper(-1);
    input._more = stepper(1);
    bindField(input, key);
    return h("div", { class: "pick-cell" },
      h("div", { class: "stepper" }, input._less, input, h("span", { text: spec.unit }), input._more), err);
  }

  function selectionPanel() {
    function line(title, make, hint) {
      return h("div", { class: "pick-line" },
        h("div", { class: "pick-label" }, h("span", { text: title }), hint ? h("small", { text: hint }) : null),
        L.CHANNELS.map(function (channel) {
          return h("div", { class: "pick-column " + channel.key }, make(channel));
        })
      );
    }
    var reset = h("button", { class: "btn sm", text: "恢复默认", on: { click: function () {
      var defaults = L.draftFrom({});
      L.POLICY_KEYS.forEach(function (key) { draft[key] = defaults[key]; paintField(key); });
      refreshBar();
    } } });
    return h("section", { class: "settings-group selection-settings" },
      h("h3", { class: "group-t" }, h("span", { text: "智能选线" }), reset),
      h("div", { class: "list" },
        line("通道", function (channel) {
          return h("div", { class: "pick-heading" }, icon(channel.icon, "var(--channel)"), h("span", { text: channel.label }));
        }),
        line("自动优选", function (channel) { return settingSwitch(channel.auto, channel.label + "自动优选"); }),
        L.POLICY_FIELDS.map(function (spec) {
          return line(spec.label, function (channel) { return policyInput(channel, spec); }, spec.min + "～" + spec.max + " " + spec.unit);
        }),
        line("尊重手动节点选择", function (channel) {
          return settingSwitch(channel.key + ".respectManual", channel.label + "尊重手动节点选择");
        })
      ),
      h("p", { class: "group-f", text: "关闭自动优选仍会检测延迟。开启手动保护后，后台不会切换你指定的节点。冷却和最低评分提升设为 0 可取消对应限制。" })
    );
  }

  function render() {
    if (!root) return;
    clear(root);
    nums = {};
    fields = {};
    var theme = PB.theme && typeof PB.theme.get === "function" ? PB.theme.get() : "auto";
    var themeSeg = seg("stTheme", [
      { v: "light", label: "浅色" },
      { v: "dark", label: "深色" },
      { v: "auto", label: "跟随系统" }
    ], theme, "sm");
    var glassNow = PB.glass && typeof PB.glass.get === "function" ? PB.glass.get() : 74;
    var glassVal = h("b", { class: "glass-val", attrs: { id: "stGlassVal" }, text: String(glassNow) });
    var glassRange = h("input", {
      class: "glass-range",
      attrs: {
        type: "range",
        min: "0",
        max: "100",
        step: "1",
        value: String(glassNow),
        id: "stGlass",
        "aria-label": "玻璃透明度"
      },
      on: {
        input: function () {
          if (PB.glass && typeof PB.glass.set === "function") PB.glass.set(Number(glassRange.value));
          var shown = PB.glass && typeof PB.glass.get === "function" ? PB.glass.get() : glassRange.value;
          glassVal.textContent = String(shown);
        }
      }
    });
    var info = coreInfo();
    var coreSub = info.path ? ((info.version ? info.version + " · " : "") + info.path) : "尚未导入 mihomo.exe";
    var ports = L.portsFrom(PB.state && PB.state.core);
    var portRows = PORTS.map(function (item) {
      var num = h("button", {
        class: "mono pb-num", text: String(ports[item[0]]),
        attrs: { type: "button", title: "修改" + item[1] },
        on: { click: function () { editPorts(item[0]); } }
      });
      nums[item[0]] = num;
      var rowClass = "row has-ic" + (item[0] === "speed" ? " pb-port" : "");
      return h("div", { class: rowClass },
        icon(item[3], item[4]),
        h("div", { class: "row-main" },
          h("div", { class: "row-title", text: item[1] }),
          h("div", { class: "row-sub", text: item[2] })
        ),
        num
      );
    });
    var delayInput = h("input", {
      class: "field mono",
      attrs: { "aria-label": "延迟测试地址", value: draft.delayTestURL, spellcheck: "false", placeholder: "http://www.gstatic.com/generate_204" }
    });
    var speedInput = h("input", {
      class: "field mono",
      attrs: {
        "aria-label": "下载测速 URL",
        value: draft.speedTestURL,
        spellcheck: "false",
        placeholder: "https://speed.cloudflare.com/__down?bytes=10485760"
      }
    });
    fields.delayTestURL = delayInput;
    fields.speedTestURL = speedInput;
    mbSeg = seg("stMaxMB", [
      { v: 5, label: "5 MB" },
      { v: 10, label: "10 MB" },
      { v: 25, label: "25 MB" },
      { v: -1, label: "无上限" }
    ], draft.speedTestMaxMB, "sm");
    fields.maxErr = h("div", { class: "row-err", text: "" });
    var prefRows = PREFS.map(function (item) {
      var title = item[0] === "syncUserEnv" ? labelOf("env") : item[1];
      var button = settingSwitch(item[0], title);
      return h("div", { class: "row" },
        h("div", { class: "row-main" },
          h("div", { class: "row-title", text: title }),
          h("div", { class: "row-sub", text: item[2] })
        ),
        button
      );
    });
    var version = (PB.state && PB.state.version) || "…";
    var update = PB.state && PB.state.update;
    var aboutSub = update && update.hasUpdate && update.latestVersion ? "发现新版本 " + update.latestVersion : "检查 GitHub Releases";
    saveText = h("span", { text: "有未保存的更改" });
    saveBtn = h("button", { class: "btn sm prominent", text: "保存", on: { click: function () { save(); } } });
    saveBar = h("div", {
      class: "savebar",
      attrs: { id: "saveBar", role: "region", "aria-label": "未保存的更改" }
    },
      h("span", { class: "caption" }, h("span", { class: "dot" }), saveText),
      h("button", { class: "btn sm plain", text: "放弃", on: { click: discard } }),
      saveBtn
    );

    add(root,
      h("div", { class: "settings" },
        settingsGroup("外观",
          h("div", { class: "list" },
            h("div", { class: "row has-ic" },
              icon("sun", "#ff9f0a"),
              h("div", { class: "row-main" },
                h("div", { class: "row-title", text: "主题" }),
                h("div", { class: "row-sub", text: "选择窗口外观" })
              ),
              themeSeg
            ),
            h("div", { class: "row has-ic" },
              icon("layers", "var(--blue)"),
              h("div", { class: "row-main" },
                h("div", { class: "row-title", text: "玻璃透明度" }),
                h("div", { class: "row-sub", text: "调节侧栏和浮层的透明度" })
              ),
              h("div", { class: "glass-ctl" }, glassRange, glassVal)
            )
          )
        ),
        settingsGroup("内核",
          h("div", { class: "list" }, h("div", { class: "row has-ic" },
            icon("bolt", "var(--green)"),
            h("div", { class: "row-main" },
              h("div", { class: "row-title", text: "mihomo 内核" }),
              h("div", { class: "row-sub", text: coreSub })
            ),
            h("div", { class: "row-actions" },
              h("button", { class: "btn sm", text: labelOf("import"), on: { click: importBinary } }),
              h("button", { class: "btn sm plain", text: "打开内核目录", on: { click: openCoreDir } }),
              h("button", { class: "btn sm plain", text: "打开配置目录", on: { click: openConfigDir } })
            )
          ))
        ),
        settingsGroup("端口分配",
          h("div", { class: "list" }, portRows),
          h("p", { class: "group-f", text: "点击端口号即可修改，运行中应用更改会重启内核。" }),
          h("button", { class: "btn sm", text: "修改端口", attrs: { id: "stEditPorts" }, on: { click: function () { editPorts(); } } })
        ),
        settingsGroup("测速",
          h("div", { class: "list" },
            fieldRow("延迟测试地址", delayInput, "返回 204 即视为可用。留空使用内置地址。"),
            fieldRow("网速测试下载地址", speedInput, "通过测速专用端口下载。留空使用 Cloudflare 测速地址。"),
            h("div", { class: "row has-ic speed-limit" },
              icon("gauge", "var(--blue)"),
              h("div", { class: "row-main" },
                h("div", { class: "row-title", text: "单节点测速流量上限" }),
                h("div", { class: "row-sub", text: "每个节点采样约 6 秒。无上限可能消耗大量流量。" }),
                fields.maxErr
              ),
              mbSeg
            )
          )
        ),
        selectionPanel(),
        settingsGroup("通用",
          h("div", { class: "list" }, prefRows)
        ),
        settingsGroup("关于",
          h("div", { class: "list" }, h("div", { class: "row has-ic" },
            icon("download", "var(--green)"),
            h("div", { class: "row-main" },
              h("div", { class: "row-title", text: "Proxy Box " + version }),
              h("div", { class: "row-sub", text: aboutSub })
            ),
            h("div", { class: "row-actions" },
              h("button", { class: "btn sm tinted", text: "检查更新", on: { click: openUpdate } }),
              h("button", { class: "btn sm plain", text: "打开发布页", on: { click: openReleases } })
            )
          ))
        ),
        saveBar
      )
    );
    // Keep Save accessible without covering the last row of visible settings.
    if (PB.setActions) PB.setActions(saveBar);
    bindField(delayInput, "delayTestURL");
    bindField(speedInput, "speedTestURL");
    bindSeg(themeSeg, function (value) {
      if (PB.theme && typeof PB.theme.set === "function") PB.theme.set(value);
    });
    bindSeg(mbSeg, function (value) {
      draft.speedTestMaxMB = Number(value);
      refreshBar();
    });
    refreshBar();
    renderedSig = L.draftSignature(draft);
    watchCompose(root);
  }

  function watchCompose(node) {
    if (!node || node._pbCompose || typeof node.addEventListener !== "function") return;
    node._pbCompose = true;
    node.addEventListener("compositionstart", function () { composing = true; });
    node.addEventListener("compositionend", function () { composing = false; });
    node.addEventListener("focusout", function () {
      if (composing) return;
      L.KEYS.forEach(paintField);
      refreshBar();
    });
  }

  function formHeld() {
    if (isDirty() || composing) return true;
    if (typeof document === "undefined" || !root || typeof root.contains !== "function") return false;
    var active = document.activeElement;
    if (!active || active === document.body) return false;
    return root.contains(active);
  }

  function paintField(key) {
    if (key === "speedTestMaxMB") {
      if (!mbSeg || typeof PB.segSet !== "function") return;
      var active = typeof document !== "undefined" ? document.activeElement : null;
      if (active && (active === mbSeg || (mbSeg.contains && mbSeg.contains(active)))) return;
      PB.segSet(mbSeg, draft.speedTestMaxMB);
      return;
    }
    var input = fields[key];
    if (!input) return;
    var active = typeof document !== "undefined" ? document.activeElement : null;
    if (active && active === input) return;
    if (typeof input.getAttribute === "function" && input.getAttribute("role") === "switch") {
      input.setAttribute("aria-checked", draft[key] ? "true" : "false");
      return;
    }
    input.value = draft[key] == null ? "" : String(draft[key]);
  }

  function applyServerConfig() {
    var merged = L.mergeServer(baseline, draft, configNow());
    var held = formHeld();
    baseline = merged.baseline;
    draft = merged.draft;
    var onPage = root && (!PB.current || PB.current() === "settings");
    if (!onPage) return;
    if (held) {
      merged.untouched.forEach(paintField);
      refreshBar();
      return;
    }
    if (renderedSig === L.draftSignature(draft) && root.querySelector && root.querySelector(".settings")) {
      refreshBar();
      return;
    }
    render();
  }

  function mergeSaved(body) {
    if (!PB.state.snapshot) PB.state.snapshot = {};
    if (!PB.state.snapshot.appConfig) PB.state.snapshot.appConfig = {};
    Object.keys(body).forEach(function (key) {
      var cfg = PB.state.snapshot.appConfig;
      if (key === "dailyRouting" || key === "aiRouting") cfg[key] = Object.assign({}, cfg[key], body[key]);
      else cfg[key] = body[key];
    });
  }

  function save(opt) {
    var result = L.validate(draft);
    paintErrors(result);
    if (!result.ok) {
      toast("请先修正标出的设置", "err");
      return Promise.resolve(false);
    }
    var body = L.changedFields(baseline, draft);
    if (!Object.keys(body).length) {
      refreshBar();
      return Promise.resolve(true);
    }
    if (saveBtn) saveBtn.disabled = true;
    return PB.api("POST", "/api/save-config", body).then(function () {
      mergeSaved(body);
      resetDraft();
      if (!opt || opt.render !== false) render();
      toast("设置已保存");
      return true;
    }).catch(function (err) {
      toast((err && err.message) || "保存失败", "err");
      refreshBar();
      return false;
    });
  }

  function discard() {
    resetDraft();
    render();
    toast("已放弃未保存的更改", "info");
  }

  function importBinary() {
    PB.api("POST", "/api/browse-core", {}).then(function (res) {
      var path = res && String(res.path || "").trim();
      if (!path) return;
      return PB.api("POST", "/api/core/import-binary", { path: path }).then(function (imported) {
        toast("已导入内核");
        if (imported && imported.path && PB.state.snapshot && PB.state.snapshot.activeClient) {
          PB.state.snapshot.activeClient.exePath = imported.path;
        }
        if (typeof PB.refreshSnapshot === "function") return PB.refreshSnapshot();
      }).then(function () {
        render();
      });
    }).catch(function (err) {
      toast((err && err.message) || "导入失败", "err");
    });
  }

  function openCoreDir() {
    var info = coreInfo();
    var target = info.dir || info.path;
    if (!target) {
      toast("还没有内核目录", "err");
      return;
    }
    PB.api("POST", "/api/open-path", { path: target, parent: !info.dir && !!info.path }).then(function () {
      toast("已打开内核目录");
    }).catch(function (err) {
      toast((err && err.message) || "打开失败", "err");
    });
  }

  function openConfigDir() {
    PB.api("POST", "/api/open-backups", {}).then(function () {
      toast("已在资源管理器中打开 ~/.proxy-box");
    }).catch(function (err) {
      toast((err && err.message) || "打开失败", "err");
    });
  }

  function openUpdate() {
    if (typeof PB.openUpdate === "function") PB.openUpdate();
    else toast("更新面板还没有准备好", "err");
  }

  function openReleases() {
    var known = PB.state.releasesUrl || "";
    var ready = known ? Promise.resolve(known) : PB.api("GET", "/api/version").then(function (data) {
      if (data && data.releasesUrl) PB.state.releasesUrl = data.releasesUrl;
      if (data && data.version) PB.state.version = data.version;
      return PB.state.releasesUrl || "";
    });
    ready.then(function (url) {
      if (!url) throw new Error("没有发布页地址");
      return PB.api("POST", "/api/open-url", { url: url });
    }).then(function () {
      toast("已打开发布页");
    }).catch(function (err) {
      toast((err && err.message) || "打开发布页失败", "err");
    });
  }

  function leave(targetId, opt) {
    var decision = L.leaveDecision({
      dirty: isDirty(),
      force: !!(opt && opt.force),
      target: targetId
    });
    if (decision.allow) return;
    var id = decision.target;
    if (!id || id === "settings" || typeof PB.openSheet !== "function") return false;
    PB.openSheet({
      title: "有未保存的更改",
      body: "离开前要保存设置吗？未保存的更改会丢失。",
      icon: '<span class="sheet-ic">' + (typeof PB.ic === "function" ? PB.ic("info") : "") + "</span>",
      actions: [
        { label: "继续编辑", kind: "plain" },
        { label: "放弃更改", kind: "plain danger-text", fn: function () {
          resetDraft();
          PB.goTab(id, { force: true });
        } },
        { label: "保存并离开", kind: "prominent", fn: function () {
          return save({ render: false }).then(function (ok) {
            if (!ok) return false;
            PB.goTab(id, { force: true });
          });
        } }
      ]
    });
    return false;
  }

  PB.registerTab("settings", {
    enter: function (node) {
      root = node;
      if (typeof PB.setChannel === "function") PB.setChannel("daily");
      if (typeof PB.topbar === "function") {
        PB.topbar({
          title: "设置",
          sub: "外观、端口、测速、智能选线与通用偏好",
          actions: "",
          acc: ""
        });
      }
      if (!isDirty()) resetDraft();
      render();
      if (typeof PB.refreshSnapshot === "function") {
        var before = JSON.stringify(configNow());
        PB.refreshSnapshot().then(function () {
          if (isDirty() || !root || (PB.current && PB.current() !== "settings")) return;
          if (JSON.stringify(configNow()) === before) return;
          resetDraft();
          render();
        }).catch(function () {});
      }
    },
    leave: leave,
    onCore: function (status) {
      paintPorts(status);
    },
    onSSE: function (msg) {
      if (!msg || msg.type !== "sync") return;
      applyServerConfig();
    }
  });

  if (typeof PB.on === "function") {
    PB.on("platform", function () {
      if (!root || (PB.current && PB.current() !== "settings")) return;
      render();
    });
  }
})();
