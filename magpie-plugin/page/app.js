// Agent Notify 的配置页：直接编辑插件选项，不用碰任何文件。页面在沙箱框架里，
// 没有网络，只通过 _magpie/bridge.js 读写本插件自己的选项；通知不从页面发出。
// 渠道、事件与 Agent 列表、默认值、表单字段与校验规则全部来自共享 schema（channels-schema.js / events-schema.js / agents-schema.js）。
// 保存时整份写回：页面上没有对应控件的字段（比如 port、cooldownSeconds）原样保留。
// 样式沿用 @magpie-community/gateway-notify 的 page/style.css（MIT）。
(function () {
  "use strict"
  var root = document.getElementById("root")
  var schema = window.AgentNotifyChannels
  var eventSchema = window.AgentNotifyEvents
  var agentSchema = window.AgentNotifyAgents
  var hookAgentHint = "<" + agentSchema.HOOK_AGENT_IDS.join("|") + ">"
  var hookAgentPlaceholder = agentSchema.HOOK_AGENT_IDS.join(", ")

  // 渠道与事件默认值由共享 schema 生成，其余字段与 options.mjs 保持一致
  var DEFAULTS = {
    enabled: true, lang: "zh",
    channels: schema.defaultChannels(),
    events: eventSchema.DEFAULT_EVENTS.slice(),
    agents: [], minSeconds: 0, includeText: true, maxTextLength: 200, accounts: true
  }
  var EVENTS = eventSchema.EVENT_PAGE_ITEMS
  var TEXT = {
    "标题": "Agent Notify",
    "开启通知": "Notifications on",
    "渠道": "Channels",
    "通知哪些事件": "What to notify",
    "需要在 Agent 里安装 hook 上报": "needs the agent's hook installed",
    "事件说明": "The gateway sees only turns that finish or fail. The others are reported by the agent's own hooks: run agent-notify install --agent " + hookAgentHint + " --magpie on each side (WSL and Windows).",
    "内容与时机": "Content and timing",
    "只通知超过（秒）的回合": "Only turns longer than (seconds)",
    "附上模型回复的开头": "Include the start of the reply",
    "回复最多保留（字）": "Reply cut to (characters)",
    "账号需要重新登录时通知": "Account needs signing in again",
    "只限这些 Agent（id，逗号分隔，留空为全部）": "Only these agents (ids, comma separated; empty for all)",
    "通知语言": "Language of the notification",
    "保存": "Save", "已保存": "Saved", "有未保存的更改": "Unsaved changes",
    "保存失败": "Could not save", "读取设置失败": "Could not read the settings"
  }
  var HINT_ZH = "网关只能看到回合完成和失败。其余事件由 Agent 自己的 hook 上报：在 WSL 和 Windows 两侧分别运行 agent-notify install --agent " + hookAgentHint + " --magpie。"
  var ui = "zh"
  function t(s) { return ui === "zh" ? (s === "事件说明" ? HINT_ZH : s === "标题" ? "Agent 通知" : s) : (TEXT[s] || s) }
  function pick(dict, fallback) { return dict ? (dict[ui] || dict.zh || dict.en || fallback || "") : (fallback || "") }
  function pickPlaceholder(p) { return typeof p === "string" ? p : pick(p, "") }

  var saved = null // 插件当前保存的选项
  var draft = null // 页面上正在编辑的
  var note = ["", false]
  var busy = false

  function el(tag, cls, text) {
    var n = document.createElement(tag)
    if (cls) n.className = cls
    if (text != null) n.textContent = text
    return n
  }
  function obj(v) { return v && typeof v === "object" && !Array.isArray(v) ? v : {} }
  function same(a, b) { return JSON.stringify(a) === JSON.stringify(b) }
  function fill(o) {
    var r = Object.assign({}, DEFAULTS, obj(o))
    r.channels = schema.normalizeChannels(r.channels)
    r.events = Array.isArray(r.events) ? r.events.map(String) : DEFAULTS.events.slice()
    r.agents = Array.isArray(r.agents) ? r.agents.map(String) : typeof r.agents === "string" && r.agents ? r.agents.split(",").map(function (s) { return s.trim() }).filter(Boolean) : []
    return r
  }
  function change() { note = ["", false]; renderBar() }

  function toggle(on, label, fn) {
    var b = el("button", "switch")
    b.type = "button"
    b.setAttribute("role", "switch")
    b.setAttribute("aria-checked", on ? "true" : "false")
    b.setAttribute("aria-label", label)
    b.addEventListener("click", function () {
      var next = b.getAttribute("aria-checked") !== "true"
      b.setAttribute("aria-checked", next ? "true" : "false")
      fn(next)
    })
    return b
  }
  function switchRow(label, on, fn, sub) {
    var row = el("div", "row")
    var name = el("span", "name", label)
    if (sub) name.appendChild(el("span", "sub", sub))
    row.append(name, toggle(on, label, fn))
    return row
  }
  function numberRow(label, key, max) {
    var row = el("div", "row")
    var l = el("label", "", label)
    var i = el("input")
    i.type = "number"; i.min = "0"; i.max = String(max); i.value = String(draft[key])
    i.id = "n-" + key; l.htmlFor = i.id
    i.addEventListener("input", function () { draft[key] = Math.max(0, Math.min(max, Number(i.value) || 0)); change() })
    row.append(l, i)
    return row
  }

  // 按共享 schema 渲染单个渠道卡片：关闭时折叠隐藏字段（保留已保存值），开启后展开字段与即时校验提示。
  function channelCard(def) {
    var cfg = draft.channels[def.id]
    var box = el("div", "box chan")
    box.setAttribute("data-channel", def.id)
    var body = null
    var hintRow = null
    var hintSpan = null

    function check() {
      if (!hintRow || !hintSpan) return
      if (!cfg.enabled) {
        hintSpan.textContent = ""
        hintSpan.className = ""
        hintRow.hidden = true
        return
      }
      var res = schema.validateChannel(def, cfg, ui)
      if (res.ok) {
        hintSpan.textContent = ""
        hintSpan.className = ""
        hintRow.hidden = true
      } else {
        hintSpan.textContent = res.message
        hintSpan.className = res.reason === "invalid" ? "warn" : ""
        hintRow.hidden = false
      }
    }

    var title = pick(def.label, def.id)
    var desc = pick(def.description, "")
    box.appendChild(switchRow(title, cfg.enabled === true, function (v) {
      cfg.enabled = v
      if (body) body.hidden = !v
      check()
      change()
    }, desc))

    if (def.fields && def.fields.length) {
      body = el("div", "chan-body")
      body.hidden = cfg.enabled !== true
      var fields = el("div", "fields")
      def.fields.forEach(function (f) {
        var fieldLabel = pick(f.label, f.key)
        var fieldId = "ch-" + def.id + "-" + f.key
        var lab = el("label", "", fieldLabel)
        lab.htmlFor = fieldId
        if (f.type === "select") {
          var sel = el("select")
          sel.id = fieldId
          var cur = cfg[f.key] != null ? String(cfg[f.key]) : String(f.default || "")
          ;(f.options || []).forEach(function (opt) {
            var o = el("option", "", pick(opt.label, opt.value))
            o.value = opt.value
            if (opt.value === cur) o.selected = true
            sel.appendChild(o)
          })
          sel.value = cur
          sel.addEventListener("change", function () {
            cfg[f.key] = sel.value
            check()
            change()
          })
          fields.append(lab, sel)
          return
        }
        if (f.type === "boolean") {
          var wrap = el("div", "field-bool")
          var textBox = el("span", "field-bool-text")
          textBox.appendChild(lab)
          if (f.hint) textBox.appendChild(el("span", "sub", pick(f.hint, "")))
          var sw = toggle(cfg[f.key] === true, fieldLabel, function (v) {
            cfg[f.key] = v
            check()
            change()
          })
          sw.id = fieldId
          wrap.append(textBox, sw)
          fields.appendChild(wrap)
          return
        }
        var inp = el("input")
        inp.id = fieldId
        inp.type = f.secret ? "password" : f.type === "number" ? "number" : "text"
        if (f.type === "number") {
          if (typeof f.min === "number") inp.min = String(f.min)
          if (typeof f.max === "number") inp.max = String(f.max)
        } else {
          inp.autocomplete = "off"
          inp.spellcheck = false
          var ph = pickPlaceholder(f.placeholder)
          if (ph) inp.placeholder = ph
        }
        inp.value = cfg[f.key] != null ? String(cfg[f.key]) : ""
        inp.addEventListener("input", function () {
          if (f.type === "number") {
            var raw = inp.value.trim()
            if (raw === "") {
              cfg[f.key] = f.default
            } else {
              var n = Number(raw)
              if (Number.isFinite(n)) {
                if (typeof f.min === "number" && n < f.min) n = f.min
                if (typeof f.max === "number" && n > f.max) n = f.max
                cfg[f.key] = f.integer ? Math.trunc(n) : n
              } else {
                cfg[f.key] = f.default
              }
            }
          } else {
            cfg[f.key] = inp.value.trim()
          }
          check()
          change()
        })
        fields.append(lab, inp)
      })
      body.appendChild(fields)
      hintRow = el("div", "hint")
      hintSpan = el("span", "")
      hintRow.appendChild(hintSpan)
      body.appendChild(hintRow)
      box.appendChild(body)
      check()
    }
    return box
  }

  var bar = el("div", "bar")
  function renderBar() {
    bar.textContent = ""
    var d = !same(draft, saved)
    var s = el("span", "status" + (note[1] ? " error" : ""), note[0] || (d ? t("有未保存的更改") : ""))
    var b = el("button", "primary", t("保存"))
    b.type = "button"
    b.disabled = !d || busy
    b.addEventListener("click", function () { save(draft, true) })
    bar.append(s, b)
  }
  function save(next, full) {
    busy = true; renderBar()
    return window.magpie.options.set(next).then(function (got) {
      saved = fill(got)
      if (full) draft = fill(got)
      note = [t("已保存"), false]
    }).catch(function () {
      note = [t("保存失败"), true]
    }).then(function () { busy = false; if (full) render(); else renderBar() })
  }

  function render() {
    root.textContent = ""
    document.documentElement.lang = ui
    var head = el("header")
    head.appendChild(el("h1", "", t("标题")))
    head.appendChild(toggle(draft.enabled !== false, t("开启通知"), function (v) {
      // 总开关立即保存，而且只保存它自己
      draft.enabled = v
      save(Object.assign({}, saved, { enabled: v }), false)
    }))
    root.appendChild(head)

    var ch = el("section")
    ch.appendChild(el("div", "head")).appendChild(el("h2", "", t("渠道")))
    schema.CHANNEL_SCHEMAS.forEach(function (def) {
      ch.appendChild(channelCard(def))
    })
    root.appendChild(ch)

    var ev = el("section")
    ev.appendChild(el("div", "head")).appendChild(el("h2", "", t("通知哪些事件")))
    var evBox = el("div", "box")
    EVENTS.forEach(function (e) {
      evBox.appendChild(switchRow(pick(e.pageLabel, e.id), draft.events.indexOf(e.id) >= 0, function (v) {
        draft.events = EVENTS.map(function (x) { return x.id }).filter(function (k) { return k === e.id ? v : draft.events.indexOf(k) >= 0 })
        change()
      }, e.hookOnly ? t("需要在 Agent 里安装 hook 上报") : ""))
    })
    ev.appendChild(evBox)
    ev.appendChild(el("p", "hint", t("事件说明")))
    root.appendChild(ev)

    var w = el("section")
    w.appendChild(el("div", "head")).appendChild(el("h2", "", t("内容与时机")))
    var box = el("div", "box")
    box.appendChild(numberRow(t("只通知超过（秒）的回合"), "minSeconds", 86400))
    box.appendChild(switchRow(t("附上模型回复的开头"), draft.includeText !== false, function (v) { draft.includeText = v; change() }))
    box.appendChild(numberRow(t("回复最多保留（字）"), "maxTextLength", 2000))
    box.appendChild(switchRow(t("账号需要重新登录时通知"), draft.accounts !== false, function (v) { draft.accounts = v; change() }))
    var ag = el("div", "row")
    var al = el("label", "", t("只限这些 Agent（id，逗号分隔，留空为全部）"))
    var ai = el("input"); ai.type = "text"; ai.placeholder = hookAgentPlaceholder; ai.style.maxWidth = "260px"; ai.spellcheck = false
    ai.id = "agents"; al.htmlFor = ai.id
    ai.value = draft.agents.join(", ")
    ai.addEventListener("input", function () { draft.agents = ai.value.split(",").map(function (s) { return s.trim() }).filter(Boolean); change() })
    ag.append(al, ai)
    box.appendChild(ag)
    var lr = el("div", "row")
    lr.appendChild(el("span", "name", t("通知语言")))
    var pickEl = el("div", "pick")
    pickEl.setAttribute("role", "group")
    pickEl.setAttribute("aria-label", t("通知语言"))
    ;[["zh", "中文"], ["en", "English"]].forEach(function (l) {
      var b = el("button", "", l[1])
      b.type = "button"
      b.setAttribute("aria-pressed", draft.lang === l[0] ? "true" : "false")
      b.addEventListener("click", function () { draft.lang = l[0]; change(); render() })
      pickEl.appendChild(b)
    })
    lr.appendChild(pickEl)
    box.appendChild(lr)
    w.appendChild(box)
    root.appendChild(w)

    root.appendChild(bar)
    renderBar()
  }

  function theme(th) { ui = th && typeof th.lang === "string" && th.lang.toLowerCase().indexOf("zh") !== 0 ? "en" : "zh" }
  window.magpie.ready.then(function (th) {
    theme(th)
    if (window.magpie.onTheme) window.magpie.onTheme(function (next) { theme(next); if (draft) render() })
    return window.magpie.options.get()
  }).then(function (o) {
    saved = fill(o); draft = fill(o); render()
  }).catch(function () {
    root.textContent = t("读取设置失败")
  })
})()
