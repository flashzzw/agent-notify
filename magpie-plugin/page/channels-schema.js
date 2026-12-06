// Channel 声明式注册 Schema 与纯校验引擎：零外部依赖、零构建，供 Bun 运行时
// （options.mjs / channels.mjs）与无网络沙箱配置页（page/app.js）共同加载。
// 新增一个渠道只需在此加一条描述符并在 channels.mjs 注册对应的发送 adapter。
(function (root) {
  "use strict"

  var LOOPBACK_HOSTS = ["127.0.0.1", "localhost", "[::1]"]

  var CHANNEL_SCHEMAS = Object.freeze([
    Object.freeze({
      id: "toast",
      defaultEnabled: true,
      label: Object.freeze({ zh: "Windows 系统通知", en: "Windows notification" }),
      description: null,
      fields: Object.freeze([])
    }),
    Object.freeze({
      id: "wecom",
      defaultEnabled: false,
      label: Object.freeze({ zh: "企业微信群机器人", en: "WeCom group robot" }),
      description: Object.freeze({
        zh: "纯文本消息，不使用 markdown",
        en: "Plain text messages, never markdown"
      }),
      fields: Object.freeze([
        Object.freeze({
          key: "webhook",
          type: "text",
          secret: true,
          required: true,
          default: "",
          label: Object.freeze({ zh: "Webhook 地址", en: "Webhook URL" }),
          placeholder: "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=…",
          url: Object.freeze({
            protocols: Object.freeze(["https:"]),
            hosts: Object.freeze(["qyapi.weixin.qq.com"]),
            pathname: "/cgi-bin/webhook/send",
            queryParams: Object.freeze(["key"]),
            allowLoopbackHttp: true
          }),
          missingMessage: Object.freeze({
            zh: "请填写 Webhook 地址，未填写前不会发送",
            en: "Enter a Webhook URL before notifications can be sent"
          }),
          invalidMessage: Object.freeze({
            zh: "地址不是企业微信群机器人的 Webhook，不会发送",
            en: "Not a WeCom group robot webhook; nothing is sent"
          })
        })
      ])
    })
  ])

  function isObj(v) {
    return v !== null && typeof v === "object" && !Array.isArray(v)
  }

  function pickText(dict, lang, fallback) {
    if (!dict) return fallback || ""
    return dict[lang] || dict.zh || dict.en || fallback || ""
  }

  function channelSchema(id) {
    for (var i = 0; i < CHANNEL_SCHEMAS.length; i++) {
      if (CHANNEL_SCHEMAS[i].id === id) return CHANNEL_SCHEMAS[i]
    }
    return undefined
  }

  function defaultChannelConfig(schema) {
    var out = { enabled: Boolean(schema.defaultEnabled) }
    var fields = schema.fields || []
    for (var i = 0; i < fields.length; i++) {
      out[fields[i].key] = fields[i].default
    }
    return out
  }

  function defaultChannels() {
    var out = {}
    for (var i = 0; i < CHANNEL_SCHEMAS.length; i++) {
      var s = CHANNEL_SCHEMAS[i]
      out[s.id] = defaultChannelConfig(s)
    }
    return out
  }

  function normalizeFieldValue(field, raw) {
    if (field.type === "number") {
      var n = Number(raw)
      if (!Number.isFinite(n)) return field.default
      if (typeof field.min === "number" && n < field.min) n = field.min
      if (typeof field.max === "number" && n > field.max) n = field.max
      return field.integer ? Math.trunc(n) : n
    }
    if (field.type === "boolean") {
      return typeof raw === "boolean" ? raw : Boolean(field.default)
    }
    return typeof raw === "string" ? raw.trim() : field.default
  }

  // 归一化单渠道配置：保留用户开关 enabled 与未知字段，不把非法配置静默改成 enabled: false。
  function normalizeChannel(schema, raw) {
    var r = isObj(raw) ? raw : {}
    var out = Object.assign({}, r)
    out.enabled = schema.defaultEnabled ? r.enabled !== false : r.enabled === true
    var fields = schema.fields || []
    for (var i = 0; i < fields.length; i++) {
      var f = fields[i]
      out[f.key] = normalizeFieldValue(f, r[f.key])
    }
    return out
  }

  // 归一化 channels 对象：先保留未知渠道键（向前/向后兼容），再归一化已注册渠道。
  function normalizeChannels(raw) {
    var r = isObj(raw) ? raw : {}
    var out = Object.assign({}, r)
    for (var i = 0; i < CHANNEL_SCHEMAS.length; i++) {
      var s = CHANNEL_SCHEMAS[i]
      out[s.id] = normalizeChannel(s, r[s.id])
    }
    return out
  }

  function validateUrl(value, rule) {
    var u
    try {
      u = new URL(String(value || ""))
    } catch (e) {
      return false
    }
    if (u.username || u.password || u.hash) return false
    if (rule.allowLoopbackHttp && u.protocol === "http:" && LOOPBACK_HOSTS.indexOf(u.hostname) >= 0) {
      return true
    }
    if (rule.protocols && rule.protocols.indexOf(u.protocol) < 0) return false
    if (rule.hosts && rule.hosts.indexOf(u.hostname) < 0) return false
    if (rule.pathname && u.pathname !== rule.pathname) return false
    if (rule.queryParams) {
      for (var i = 0; i < rule.queryParams.length; i++) {
        if (!u.searchParams.get(rule.queryParams[i])) return false
      }
    }
    return true
  }

  function validateField(field, value, lang) {
    var empty = value === undefined || value === null || value === ""
    if (empty) {
      if (field.required) {
        var label = pickText(field.label, lang, field.key)
        var fallback = lang === "en" ? ("Missing " + label) : ("请填写" + label)
        return { ok: false, reason: "missing", field: field.key, message: pickText(field.missingMessage, lang, fallback) }
      }
      return { ok: true, reason: null, field: null, message: "" }
    }
    if (field.url && !validateUrl(value, field.url)) {
      var urlFallback = lang === "en" ? "Invalid URL" : "地址格式无效"
      return { ok: false, reason: "invalid", field: field.key, message: pickText(field.invalidMessage, lang, urlFallback) }
    }
    if (field.pattern && !new RegExp(field.pattern).test(String(value))) {
      var patFallback = lang === "en" ? "Invalid value" : "格式无效"
      return { ok: false, reason: "invalid", field: field.key, message: pickText(field.invalidMessage, lang, patFallback) }
    }
    return { ok: true, reason: null, field: null, message: "" }
  }

  // 校验单个渠道配置（与 enabled 开关分离），返回 { ok, reason, field, message }。
  function validateChannel(idOrSchema, cfg, lang) {
    var schema = typeof idOrSchema === "string" ? channelSchema(idOrSchema) : idOrSchema
    if (!schema) return { ok: false, reason: "unknown", field: null, message: "" }
    var c = isObj(cfg) ? cfg : {}
    var fields = schema.fields || []
    var l = lang === "en" ? "en" : "zh"
    for (var i = 0; i < fields.length; i++) {
      var res = validateField(fields[i], c[fields[i].key], l)
      if (!res.ok) return res
    }
    return { ok: true, reason: null, field: null, message: "" }
  }

  function isChannelActive(idOrSchema, cfg) {
    var schema = typeof idOrSchema === "string" ? channelSchema(idOrSchema) : idOrSchema
    if (!schema || !isObj(cfg) || cfg.enabled !== true) return false
    return validateChannel(schema, cfg).ok
  }

  function secretFieldKeys(idOrSchema) {
    var schema = typeof idOrSchema === "string" ? channelSchema(idOrSchema) : idOrSchema
    if (!schema) return []
    var out = []
    var fields = schema.fields || []
    for (var i = 0; i < fields.length; i++) {
      if (fields[i].secret) out.push(fields[i].key)
    }
    return out
  }

  var api = {
    CHANNEL_SCHEMAS: CHANNEL_SCHEMAS,
    channelSchema: channelSchema,
    defaultChannelConfig: defaultChannelConfig,
    defaultChannels: defaultChannels,
    normalizeChannel: normalizeChannel,
    normalizeChannels: normalizeChannels,
    validateChannel: validateChannel,
    isChannelActive: isChannelActive,
    secretFieldKeys: secretFieldKeys
  }

  if (typeof module === "object" && module && module.exports) {
    module.exports = api
  } else if (root) {
    root.AgentNotifyChannels = api
  }
})(typeof globalThis !== "undefined" ? globalThis : typeof window !== "undefined" ? window : this)
