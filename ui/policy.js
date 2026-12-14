(function () {
  "use strict";
  var esc = PB.esc,
    ic = PB.ic;
  var nodeLabel = PB.nodeLabel || esc;
  var names = { dedicated: "专属通道", proxy: "日常代理", direct: "直连", node: "指定节点" };

  function sections(active) {
    var mode = PB.state.core && PB.state.core.mode;
    var controls = PB.segHTML(
      "route-sections",
      [
        { v: "apps", html: ic("desktop") + "应用规则" },
        { v: "sites", html: ic("globe") + "网站规则" }
      ],
      active
    );
    var note =
      mode && mode !== "rule"
        ? "当前不是规则模式，切回规则分流后生效"
        : active === "apps"
          ? "应用规则优先于网站规则，仅影响新连接"
          : "子域名优先，同域名精确匹配优先";
    return '<div class="policy-sections">' + controls + '<span class="caption">' + note + "</span></div>";
  }

  function siteActions() {
    return '<button type="button" class="btn prominent" id="siteAdd">' + ic("plus") + "添加网站</button>";
  }

  function sitesHTML(header, sites, error) {
    var list = sites
      .map(function (s, i) {
        var via = s.policy === "node" ? s.node : names[s.policy];
        var index = ' data-index="' + i + '"';
        return (
          '<div class="row site-row"><span class="site-icon">' +
          ic("globe") +
          "</span>" +
          '<div class="row-main"><div class="row-title ellipsis" title="' +
          esc(s.domain) +
          '">' +
          esc(s.domain) +
          "</div>" +
          '<div class="row-sub">' +
          (s.matchMode === "exact" ? "仅此域名" : "含所有子域名") +
          (s.missing ? ' · <span class="row-err">节点缺失，连接被阻止</span>' : "") +
          "</div></div>" +
          '<button class="btn sm site-via" data-act="site-edit"' +
          index +
          ' title="修改策略">' +
          ic("pencil") +
          '<span class="ellipsis">' +
          (s.policy === "node" ? nodeLabel(via) : esc(via)) +
          "</span></button>" +
          PB.sw(s.enabled, 'data-act="site-toggle" aria-label="启用 ' + esc(s.domain) + '"' + index, false, "sm") +
          '<button class="ibtn" data-act="site-delete" title="删除规则"' +
          index +
          ">" +
          ic("trash") +
          "</button></div>"
        );
      })
      .join("");
    var empty =
      '<div class="empty"><div class="empty-ic">' +
      ic("globe") +
      '</div><h3 class="empty-t">为网站选择出口</h3>' +
      '<p class="caption">添加完整域名，也可以同时匹配它的子域名。</p>' +
      '<button class="btn prominent" data-act="site-add">' +
      ic("plus") +
      "添加网站</button></div>";
    return (
      '<div class="routes-page">' +
      header +
      (error
        ? '<div class="notice warn">' + esc(error) + '<button class="btn sm" data-act="site-retry">重试</button></div>'
        : list
          ? '<section class="list">' + list + "</section>"
          : empty) +
      "</div>"
    );
  }

  function siteAction(action, site, reload) {
    if (action === "site-retry") return reload();
    if (action === "site-add") return editSite(null, "", reload);
    if (!site) return;
    if (action === "site-edit") return editSite(site, "", reload);
    if (action === "site-delete")
      return PB.confirmSheet({
        title: "删除网站规则？",
        body: esc(site.domain) + " 将恢复默认分流。",
        danger: true,
        okLabel: "删除",
        onOk: function () {
          return PB.api("DELETE", "/api/routes/sites", site).then(reload);
        }
      });
    if (action === "site-toggle") {
      PB.api("POST", "/api/routes/sites", Object.assign({}, site, { enabled: !site.enabled }))
        .then(reload)
        .catch(function (err) {
          PB.toast(err.message, "err");
        });
    }
  }

  function pin(app, done) {
    edit(app, null, "", done);
  }
  function editSite(site, host, done) {
    edit(null, site, host, done);
  }
  function edit(app, site, host, done) {
    var initial = app || site || {};
    var policy = app ? "node" : initial.policy || "dedicated";
    var targets = [],
      chosen = null,
      loaded = false,
      loading = false;
    var scopes = [{v:"exact",label:"仅此域名"}, {v:"suffix",label:"包含所有子域名"}];
    var policies = Object.keys(names).map(function (v) { return {v:v,label:names[v]}; });
    var domainFields = app
      ? ""
      : '<label class="fl">网站域名<input class="field" id="ruleHost" placeholder="example.com" value="' +
        esc(initial.domain || host || "") +
        '" ' +
        (site ? "readonly" : "autofocus") +
        "></label>" +
        '<div class="fl">匹配范围' +
        PB.choiceHTML("ruleType", "匹配范围", scopes, initial.matchMode || "exact", !!site) + "</div>" +
        '<div class="fl">分流策略' +
        PB.choiceHTML("rulePolicy", "分流策略", policies, policy) + "</div>";
    PB.openSheet({
      title: app ? "指定独立节点" : site ? "修改网站策略" : "添加网站规则",
      sub: app ? app.name || app.exeName : "规则模式下对新连接生效，应用规则优先",
      body:
        '<div class="form">' +
        domainFields +
        '<div id="pinFields" class="form" hidden>' +
        '<input class="field" id="pinQuery" type="search" placeholder="搜索节点或订阅" aria-label="搜索节点或订阅" ' +
        (app ? "autofocus" : "") +
        ">" +
        '<div id="pinChoices" class="pin-choices"></div>' +
        '<div class="caption">独立于日常与专属通道。订阅停用或节点消失时，此规则会阻止连接，直至重新指定节点或恢复默认。</div></div>' +
        '<div id="ruleError" class="row-err" role="alert"></div></div>',
      onMount: function (card) {
        var pane = card.querySelector("#pinFields"),
          list = card.querySelector("#pinChoices"),
          input = card.querySelector("#pinQuery");
        var error = card.querySelector("#ruleError");
        function render() {
          var q = input.value.toLowerCase().trim();
          var html = targets
            .map(function (t, i) {
              if (!(t.node + " " + t.subscription).toLowerCase().includes(q)) return "";
              return (
                '<button type="button" data-target="' +
                i +
                '" aria-pressed="' +
                (chosen === t) +
                '"><span class="ellipsis">' +
                nodeLabel(t.node) +
                '</span><small class="ellipsis">' +
                esc(t.subscription) +
                "</small>" +
                (chosen === t ? ic("check") : "") +
                "</button>"
              );
            })
            .join("");
          list.innerHTML =
            html || '<p class="caption">' + (q ? "没有匹配节点" : "请启动内核并更新订阅后再选择节点") + "</p>";
        }
        function update() {
          error.textContent = "";
          pane.hidden = policy !== "node";
          if (pane.hidden || loaded || loading) return;
          loading = true;
          list.textContent = "正在读取节点…";
          PB.api("GET", "/api/routes/targets")
            .then(function (data) {
              targets = data.targets || [];
              chosen = targets.find(function (t) {
                return t.node === initial.node && t.provider === initial.provider;
              });
              loaded = true;
              render();
            })
            .catch(function (err) {
              list.textContent = err.message + "。请启动内核后重试。";
            })
            .finally(function () {
              loading = false;
            });
        }
        if (!app) {
          PB.mountChoice(card.querySelector("#ruleType"), "匹配范围", scopes);
          PB.mountChoice(card.querySelector("#rulePolicy"), "分流策略", policies, function (value) {
            policy = value;
            update();
          });
        }
        input.oninput = function () {
          if (loaded) render();
        };
        list.onclick = function (e) {
          var b = e.target.closest("[data-target]");
          if (!b) return;
          chosen = targets[Number(b.dataset.target)];
          error.textContent = "";
          render();
        };
        update();
      },
      actions: [
        { label: "取消" },
        {
          label: "保存",
          kind: "prominent",
          fn: function (btn, card) {
            var error = card.querySelector("#ruleError");
            if (policy === "node" && !chosen) {
              error.textContent = "请先选择一个节点";
              return false;
            }
            var body = app
              ? PBTools.routePayload(app, policy)
              : {
                  domain: card.querySelector("#ruleHost").value.trim(),
                  matchMode: card.querySelector("#ruleType").value,
                  policy: policy,
                  enabled: true
                };
            if (policy === "node") {
              body.node = chosen.node;
              body.provider = chosen.provider;
            }
            return PB.api("POST", app ? "/api/apps/routes" : "/api/routes/sites", body)
              .then(function () {
                PB.toast("分流规则已保存", "ok");
                if (done) return done();
                if (!app) PB.sitesChanged();
              })
              .catch(function (err) {
                error.textContent = err.message;
                return false;
              });
          }
        }
      ]
    });
  }

  function pick(group, busy) {
    var ai = group === "ai";
    var channel = ai ? "专属通道" : "日常代理";
    PB.openSheet({
      title: channel + "智能优选",
      icon: '<span class="sheet-ic">' + ic("sparkle") + "</span>",
      body:
        "<p>测试当前通道的可用节点，结合近期延迟波动、探测成功率和 30 分钟内的测速结果评分。成功后切换到推荐节点并解除本通道手动锁定，不影响独立绑定。</p>" +
        (ai
          ? '<label class="service-option"><input id="serviceProbe" type="checkbox">额外检测前三名到 OpenAI 的连通性</label><p class="caption">开启后会通过候选节点访问 api.openai.com，不验证账号权限。</p>'
          : "") +
        '<div class="row-err" id="pickError" role="alert"></div>',
      actions: [
        { label: "取消" },
        {
          label: "开始优选",
          kind: "prominent",
          fn: function (btn, card) {
            busy(true);
            btn.textContent = "正在检测…";
            var status = card.querySelector("#pickError");
            status.textContent = "";
            var probe = ai && card.querySelector("#serviceProbe").checked;
            return PB.api("POST", "/api/optimize-node", { group: ai ? "🤖 AI-IDE" : "PROXY", checkService: probe })
              .then(function (data) {
                if (data.snapshot) PB.state.snapshot = data.snapshot;
                if (!btn.isConnected || !card.closest(".open")) {
                  PB.toast(data.message, "ok");
                  return false;
                }
                var result = data.result;
                var rows = result.ranking
                  .map(function (r) {
                    var metrics = [
                      r.delay + " ms",
                      r.samples ? "历史 " + r.success + "/" + r.samples + " · 波动 " + r.jitter + " ms" : "暂无历史"
                    ];
                    if (r.speed) metrics.push(r.speed.toFixed(1) + " MB/s");
                    if (r.service) metrics.push(r.service === "ok" ? "OpenAI 可达" : "OpenAI 未通过");
                    return (
                      '<div class="pick-result"><span><b>' +
                      nodeLabel(r.name) +
                      "</b><small>" +
                      esc(metrics.join(" · ")) +
                      "</small></span><strong>" +
                      Number(r.score).toFixed(1) +
                      "</strong></div>"
                    );
                  })
                  .join("");
                PB.openSheet({
                  title: result.switched ? "已切换节点" : "已保留当前节点",
                  sub: channel + " · " + result.reason,
                  body:
                    '<div class="pick-best">' +
                    nodeLabel(result.selectedNode) +
                    '</div><p class="caption">' +
                    result.aliveCount +
                    " 个可用 / " +
                    result.testedCount +
                    " 个候选 · 综合评分</p>" +
                    rows,
                  actions: [{ label: "完成", kind: "prominent" }]
                });
                return false;
              })
              .catch(function (err) {
                if (btn.isConnected) status.textContent = err.message;
                else PB.toast(err.message, "err");
                btn.textContent = "重新优选";
                return false;
              })
              .finally(function () {
                busy(false);
              });
          }
        }
      ]
    });
  }
  PB.policy = { sections, siteActions, sitesHTML, siteAction, editSite, pin, pick };
})();
