// Channel 声明式注册 Schema 与纯校验引擎：零外部依赖、零构建，供 Bun 运行时
// （options.mjs / channels.mjs）与无网络沙箱配置页（page/app.js）共同加载。
// 新增一个渠道只需在此加一条描述符并在 channels.mjs 注册对应的发送 adapter。
(function (root) {
  "use strict"

  var LOOPBACK_HOSTS = ["127.0.0.1", "localhost", "[::1]"]
  var FORBIDDEN_WEBHOOK_HEADERS = Object.freeze([
    "host",
    "content-length",
    "content-type",
    "transfer-encoding",
    "connection"
  ])

  var NTFY_PRIORITY_OPTIONS = Object.freeze([
    Object.freeze({ value: "auto", label: Object.freeze({ zh: "按事件自动", en: "Auto by event" }) }),
    Object.freeze({ value: "5", label: Object.freeze({ zh: "5 · 紧急 (max)", en: "5 · Max" }) }),
    Object.freeze({ value: "4", label: Object.freeze({ zh: "4 · 高 (high)", en: "4 · High" }) }),
    Object.freeze({ value: "3", label: Object.freeze({ zh: "3 · 默认 (default)", en: "3 · Default" }) }),
    Object.freeze({ value: "2", label: Object.freeze({ zh: "2 · 低 (low)", en: "2 · Low" }) }),
    Object.freeze({ value: "1", label: Object.freeze({ zh: "1 · 最低 (min)", en: "1 · Min" }) })
  ])

  var CHANNEL_SCHEMAS = Object.freeze([
    Object.freeze({
      id: "toast",
      defaultEnabled: true,
      label: Object.freeze({ zh: "Windows 系统通知", en: "Windows notification" }),
      description: Object.freeze({
        zh: "支持 Windows 10/11 与 WSL；自动注册按 Agent 区分的身份",
        en: "Windows 10/11 and WSL with per-agent identity"
      }),
      fields: Object.freeze([
        Object.freeze({
          key: "urgent",
          type: "boolean",
          secret: false,
          required: false,
          default: false,
          label: Object.freeze({
            zh: "Win11 紧急通知（高优事件）",
            en: "Win11 urgent alerts (high-priority)"
          })
        })
      ])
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
    }),
    Object.freeze({
      id: "ntfy",
      defaultEnabled: false,
      label: Object.freeze({ zh: "ntfy", en: "ntfy" }),
      description: Object.freeze({
        zh: "支持 ntfy.sh 或自建服务，JSON 发布",
        en: "ntfy.sh or self-hosted server via JSON publish"
      }),
      fields: Object.freeze([
        Object.freeze({
          key: "topic",
          type: "text",
          secret: false,
          required: true,
          default: "",
          label: Object.freeze({ zh: "主题（Topic）", en: "Topic" }),
          placeholder: "my-agent-notify",
          pattern: "^[A-Za-z0-9_-]{1,64}$",
          missingMessage: Object.freeze({
            zh: "请填写 Topic，未填写前不会发送",
            en: "Enter a topic before notifications can be sent"
          }),
          invalidMessage: Object.freeze({
            zh: "Topic 仅支持字母、数字、下划线和连字符（1–64 字符）",
            en: "Topic must be 1–64 letters, digits, underscores, or hyphens"
          })
        }),
        Object.freeze({
          key: "server",
          type: "text",
          secret: false,
          required: false,
          default: "",
          label: Object.freeze({ zh: "服务地址（可选）", en: "Server URL (optional)" }),
          placeholder: "https://ntfy.sh",
          url: Object.freeze({
            protocols: Object.freeze(["https:", "http:"]),
            noSearch: true
          }),
          invalidMessage: Object.freeze({
            zh: "服务地址须为有效的 http(s) URL（不含查询参数）",
            en: "Server URL must be a valid http(s) URL without query parameters"
          })
        }),
        Object.freeze({
          key: "token",
          type: "text",
          secret: true,
          required: false,
          default: "",
          label: Object.freeze({ zh: "访问令牌（可选）", en: "Access token (optional)" }),
          placeholder: "tk_…",
          pattern: "^[^\\r\\n]+$",
          invalidMessage: Object.freeze({
            zh: "访问令牌不能包含换行符",
            en: "Access token must not contain line breaks"
          })
        }),
        Object.freeze({
          key: "priority",
          type: "select",
          secret: false,
          required: false,
          default: "auto",
          label: Object.freeze({ zh: "优先级", en: "Priority" }),
          options: NTFY_PRIORITY_OPTIONS
        })
      ])
    }),
    Object.freeze({
      id: "bark",
      defaultEnabled: false,
      label: Object.freeze({ zh: "Bark", en: "Bark" }),
      description: Object.freeze({
        zh: "iOS 推送，支持 api.day.app 或自建 bark-server",
        en: "iOS push via api.day.app or self-hosted bark-server"
      }),
      fields: Object.freeze([
        Object.freeze({
          key: "key",
          type: "text",
          secret: true,
          required: true,
          default: "",
          label: Object.freeze({ zh: "Device Key", en: "Device key" }),
          placeholder: "YourBarkDeviceKey",
          pattern: "^[^\\s/?#\\\\]+$",
          missingMessage: Object.freeze({
            zh: "请填写 Device Key，未填写前不会发送",
            en: "Enter a Device key before notifications can be sent"
          }),
          invalidMessage: Object.freeze({
            zh: "请填写 Device Key 本身（不要包含空格或完整 URL）",
            en: "Enter only the Device key (no spaces or full URL)"
          })
        }),
        Object.freeze({
          key: "server",
          type: "text",
          secret: false,
          required: false,
          default: "",
          label: Object.freeze({ zh: "服务地址（可选）", en: "Server URL (optional)" }),
          placeholder: "https://api.day.app",
          url: Object.freeze({
            protocols: Object.freeze(["https:", "http:"]),
            noSearch: true
          }),
          invalidMessage: Object.freeze({
            zh: "服务地址须为有效的 http(s) URL（不含查询参数）",
            en: "Server URL must be a valid http(s) URL without query parameters"
          })
        }),
        Object.freeze({
          key: "group",
          type: "text",
          secret: false,
          required: false,
          default: "",
          label: Object.freeze({ zh: "分组（可选）", en: "Group (optional)" }),
          placeholder: "Agent Notify"
        }),
        Object.freeze({
          key: "sound",
          type: "text",
          secret: false,
          required: false,
          default: "",
          label: Object.freeze({ zh: "铃声（可选）", en: "Sound (optional)" }),
          placeholder: "bell"
        })
      ])
    }),
    Object.freeze({
      id: "gotify",
      defaultEnabled: false,
      label: Object.freeze({ zh: "Gotify", en: "Gotify" }),
      description: Object.freeze({
        zh: "自建推送服务，经 X-Gotify-Key 鉴权",
        en: "Self-hosted push server using X-Gotify-Key"
      }),
      fields: Object.freeze([
        Object.freeze({
          key: "server",
          type: "text",
          secret: false,
          required: true,
          default: "",
          label: Object.freeze({ zh: "服务地址", en: "Server URL" }),
          placeholder: "https://gotify.example.com",
          url: Object.freeze({
            protocols: Object.freeze(["https:", "http:"]),
            noSearch: true
          }),
          missingMessage: Object.freeze({
            zh: "请填写 Gotify 服务地址，未填写前不会发送",
            en: "Enter the Gotify server URL before notifications can be sent"
          }),
          invalidMessage: Object.freeze({
            zh: "Gotify 服务地址须为有效的 http(s) URL（不含查询参数）",
            en: "Gotify server must be a valid http(s) URL without query parameters"
          })
        }),
        Object.freeze({
          key: "token",
          type: "text",
          secret: true,
          required: true,
          default: "",
          label: Object.freeze({ zh: "应用 Token", en: "App token" }),
          placeholder: "Axxxxxxxxxxxxxx",
          pattern: "^[^\\r\\n\\s]+$",
          missingMessage: Object.freeze({
            zh: "请填写应用 Token，未填写前不会发送",
            en: "Enter an app token before notifications can be sent"
          }),
          invalidMessage: Object.freeze({
            zh: "应用 Token 不能包含空白或换行符",
            en: "App token must not contain whitespace or line breaks"
          })
        }),
        Object.freeze({
          key: "priority",
          type: "number",
          integer: true,
          min: 0,
          max: 10,
          secret: false,
          required: false,
          default: 5,
          label: Object.freeze({ zh: "优先级（0–10）", en: "Priority (0–10)" })
        })
      ])
    }),
    Object.freeze({
      id: "serverchan",
      defaultEnabled: false,
      label: Object.freeze({ zh: "Server酱", en: "ServerChan" }),
      description: Object.freeze({
        zh: "支持 Server酱 Turbo（SCT…）与 Server酱³（sctp…）",
        en: "Supports ServerChan Turbo (SCT…) and ServerChan³ (sctp…)"
      }),
      fields: Object.freeze([
        Object.freeze({
          key: "key",
          type: "text",
          secret: true,
          required: true,
          default: "",
          label: Object.freeze({ zh: "SendKey", en: "SendKey" }),
          placeholder: Object.freeze({
            zh: "SCT… 或 sctp<uid>t…",
            en: "SCT… or sctp<uid>t…"
          }),
          pattern: "^(?:SCT(?![Pp]\\d)[A-Za-z0-9_-]+|(?:sctp|SCTP)\\d+[tT][A-Za-z0-9_-]+)$",
          missingMessage: Object.freeze({
            zh: "请填写 SendKey，未填写前不会发送",
            en: "Enter a SendKey before notifications can be sent"
          }),
          invalidMessage: Object.freeze({
            zh: "SendKey 须以 SCT（Turbo）或 sctp<uid>t（Server酱³）开头",
            en: "SendKey must start with SCT (Turbo) or sctp<uid>t (ServerChan³)"
          })
        })
      ])
    }),
    Object.freeze({
      id: "slack",
      defaultEnabled: false,
      label: Object.freeze({ zh: "Slack", en: "Slack" }),
      description: Object.freeze({
        zh: "Slack Incoming Webhook 纯文本消息",
        en: "Slack Incoming Webhook plain text message"
      }),
      fields: Object.freeze([
        Object.freeze({
          key: "webhook",
          type: "text",
          secret: true,
          required: true,
          default: "",
          label: Object.freeze({ zh: "Webhook 地址", en: "Webhook URL" }),
          placeholder: "https://hooks.slack.com/services/T…/B…/…",
          url: Object.freeze({
            protocols: Object.freeze(["https:"]),
            hosts: Object.freeze(["hooks.slack.com"]),
            pathnamePrefix: "/services/",
            allowLoopbackHttp: true
          }),
          missingMessage: Object.freeze({
            zh: "请填写 Slack Webhook 地址，未填写前不会发送",
            en: "Enter a Slack Webhook URL before notifications can be sent"
          }),
          invalidMessage: Object.freeze({
            zh: "地址不是 Slack Incoming Webhook（hooks.slack.com/services/…），不会发送",
            en: "Not a Slack Incoming Webhook (hooks.slack.com/services/…); nothing is sent"
          })
        })
      ])
    }),
    Object.freeze({
      id: "webhook",
      defaultEnabled: false,
      label: Object.freeze({ zh: "自定义 Webhook", en: "Custom Webhook" }),
      description: Object.freeze({
        zh: "向任意 HTTP(S) 接口 POST 结构化事件 JSON",
        en: "POST structured event JSON to any HTTP(S) endpoint"
      }),
      fields: Object.freeze([
        Object.freeze({
          key: "url",
          type: "text",
          secret: true,
          required: true,
          default: "",
          label: Object.freeze({ zh: "Webhook 地址", en: "Webhook URL" }),
          placeholder: "https://example.com/hook",
          url: Object.freeze({
            protocols: Object.freeze(["https:", "http:"])
          }),
          missingMessage: Object.freeze({
            zh: "请填写 Webhook 地址，未填写前不会发送",
            en: "Enter a Webhook URL before notifications can be sent"
          }),
          invalidMessage: Object.freeze({
            zh: "Webhook 地址须为有效的 http(s) URL",
            en: "Webhook URL must be a valid http(s) URL"
          })
        }),
        Object.freeze({
          key: "headerName",
          type: "text",
          secret: false,
          required: false,
          default: "",
          label: Object.freeze({ zh: "认证请求头（可选）", en: "Auth header name (optional)" }),
          placeholder: "Authorization",
          pattern: "^[A-Za-z0-9-]+$",
          forbiddenValues: FORBIDDEN_WEBHOOK_HEADERS,
          invalidMessage: Object.freeze({
            zh: "请求头名须为合法字段名，且不能覆盖 Host / Content-Type 等保留头",
            en: "Header name must be a valid token and cannot override reserved headers"
          })
        }),
        Object.freeze({
          key: "headerValue",
          type: "text",
          secret: true,
          required: false,
          default: "",
          label: Object.freeze({ zh: "认证头的值（可选）", en: "Auth header value (optional)" }),
          placeholder: "Bearer …",
          pattern: "^[^\\r\\n]+$",
          invalidMessage: Object.freeze({
            zh: "认证头的值不能包含换行符",
            en: "Auth header value must not contain line breaks"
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

  function hasOption(field, value) {
    var opts = field.options || []
    for (var i = 0; i < opts.length; i++) {
      if (opts[i].value === value) return true
    }
    return false
  }

  function normalizeFieldValue(field, raw) {
    if (field.type === "number") {
      if (raw === undefined || raw === null || raw === "" || typeof raw === "boolean") {
        return field.default
      }
      var n = Number(raw)
      if (!Number.isFinite(n)) return field.default
      if (typeof field.min === "number" && n < field.min) n = field.min
      if (typeof field.max === "number" && n > field.max) n = field.max
      return field.integer ? Math.trunc(n) : n
    }
    if (field.type === "boolean") {
      return typeof raw === "boolean" ? raw : Boolean(field.default)
    }
    if (field.type === "select") {
      var s = typeof raw === "string" ? raw.trim()
        : typeof raw === "number" && Number.isFinite(raw) ? String(raw)
        : ""
      return hasOption(field, s) ? s : field.default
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
    if (rule.noSearch && u.search) return false
    if (rule.allowLoopbackHttp && u.protocol === "http:" && LOOPBACK_HOSTS.indexOf(u.hostname) >= 0) {
      return true
    }
    if (rule.protocols && rule.protocols.indexOf(u.protocol) < 0) return false
    if (rule.hosts && rule.hosts.indexOf(u.hostname) < 0) return false
    if (rule.pathname && u.pathname !== rule.pathname) return false
    if (rule.pathnamePrefix) {
      if (u.pathname.indexOf(rule.pathnamePrefix) !== 0 || u.pathname.length <= rule.pathnamePrefix.length) {
        return false
      }
    }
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
    if (field.type === "select" && !hasOption(field, String(value))) {
      var optFallback = lang === "en" ? "Invalid option" : "选项无效"
      return { ok: false, reason: "invalid", field: field.key, message: pickText(field.invalidMessage, lang, optFallback) }
    }
    if (field.type === "number") {
      var n = Number(value)
      var badNum = !Number.isFinite(n) ||
        (field.integer && Math.trunc(n) !== n) ||
        (typeof field.min === "number" && n < field.min) ||
        (typeof field.max === "number" && n > field.max)
      if (badNum) {
        var numFallback = lang === "en" ? "Invalid number" : "数值超出允许范围"
        return { ok: false, reason: "invalid", field: field.key, message: pickText(field.invalidMessage, lang, numFallback) }
      }
    }
    if (field.url && !validateUrl(value, field.url)) {
      var urlFallback = lang === "en" ? "Invalid URL" : "地址格式无效"
      return { ok: false, reason: "invalid", field: field.key, message: pickText(field.invalidMessage, lang, urlFallback) }
    }
    if (field.pattern && !new RegExp(field.pattern, field.patternFlags || "").test(String(value))) {
      var patFallback = lang === "en" ? "Invalid value" : "格式无效"
      return { ok: false, reason: "invalid", field: field.key, message: pickText(field.invalidMessage, lang, patFallback) }
    }
    if (field.forbiddenValues) {
      var lower = String(value).toLowerCase()
      if (field.forbiddenValues.indexOf(lower) >= 0) {
        var forbidFallback = lang === "en" ? "Value not allowed" : "不允许使用该值"
        return { ok: false, reason: "invalid", field: field.key, message: pickText(field.invalidMessage, lang, forbidFallback) }
      }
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
    FORBIDDEN_WEBHOOK_HEADERS: FORBIDDEN_WEBHOOK_HEADERS,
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
