// Channel 注册与受控传输 module：统一管理各渠道发送 adapter、HTTP 请求超时与
// 凭据脱敏。send() 永不抛错，只返回 { ok, error? }，并在 seam 出口兜底净化所有
// secret 字段与 URL，防止 Webhook / Token 流入日志。
import { now } from "./clock.mjs"
import channelSchemaModule from "./page/channels-schema.js"
import eventSchemaModule from "./page/events-schema.js"
import { send as toast } from "./toast.mjs"

const { secretFieldKeys, FORBIDDEN_WEBHOOK_HEADERS } = channelSchemaModule
const { URGENT_EVENTS } = eventSchemaModule

const DEFAULT_TIMEOUT = 10_000
const DEFAULT_NTFY_SERVER = "https://ntfy.sh"
const DEFAULT_BARK_SERVER = "https://api.day.app"

// 各渠道消息体的安全字节上限，避免触发上游硬限制（如企业微信 2KB、APNs/ntfy 4KB）。
const WECOM_BYTES = 2048
const TITLE_BYTES = 256
const NTFY_BODY_BYTES = 3800
const BARK_BODY_BYTES = 3200
const GOTIFY_BODY_BYTES = 8192
const SERVERCHAN_BODY_BYTES = 30_000
const SLACK_TEXT_BYTES = 16_384

const URGENT_KINDS = new Set(URGENT_EVENTS)
const LOW_KINDS = new Set(["run_interrupted", "subagent_completed"])
const NTFY_TAGS = {
  permission_required: "bell",
  input_required: "keyboard",
  run_completed: "white_check_mark",
  run_failed: "x",
  run_interrupted: "stop_sign",
  subagent_completed: "robot",
  tool_failed: "warning",
  account: "key",
  test: "bell",
}
const FORBIDDEN_HEADERS = new Set(FORBIDDEN_WEBHOOK_HEADERS)

// 按字节截断，不拆开一个多字节字符
function cutBytes(text, max) {
  const str = String(text ?? "")
  const bytes = Buffer.from(str, "utf8")
  if (bytes.length <= max) return str
  let end = max - Buffer.byteLength("…")
  while (end > 0 && (bytes[end] & 0xc0) === 0x80) end--
  return `${bytes.subarray(0, end).toString("utf8")}…`
}

const trimSlash = (url) => String(url ?? "").trim().replace(/\/+$/, "")
const plainText = (message) => `${message.emoji} ${message.title}${message.body ? `\n${message.body}` : ""}`
const fallbackBody = (message) => String(message.body ?? "").trim() || message.title || ""

// 统一受控 HTTP 传输：固定超时、分类传输错误、不透出原异常消息里的 URL 或令牌。
function createTransport(opts = {}) {
  const fetchImpl = opts.fetch ?? globalThis.fetch
  const defaultTimeout = opts.timeoutMs ?? DEFAULT_TIMEOUT

  async function request(url, init = {}) {
    const timeoutMs = init.timeoutMs ?? defaultTimeout
    let res
    try {
      res = await fetchImpl(url, {
        method: init.method ?? "POST",
        headers: init.headers,
        body: init.body,
        signal: AbortSignal.timeout(timeoutMs),
      })
    } catch (e) {
      return { ok: false, error: e?.name === "TimeoutError" ? "timeout" : "request failed" }
    }
    if (!res.ok) return { ok: false, error: `http ${res.status}` }
    if (init.parseJson === false) return { ok: true, status: res.status, data: null }
    try {
      return { ok: true, status: res.status, data: await res.json() }
    } catch {
      return { ok: false, error: "invalid response" }
    }
  }

  function postJson(url, payload, init = {}) {
    return request(url, {
      ...init,
      method: init.method ?? "POST",
      headers: { ...(init.headers ?? {}), "content-type": "application/json; charset=utf-8" },
      body: JSON.stringify(payload),
    })
  }

  function postForm(url, fields, init = {}) {
    const params = new URLSearchParams()
    for (const [k, v] of Object.entries(fields ?? {})) {
      if (v !== undefined && v !== null) params.set(k, String(v))
    }
    return request(url, {
      ...init,
      method: init.method ?? "POST",
      headers: { ...(init.headers ?? {}), "content-type": "application/x-www-form-urlencoded; charset=utf-8" },
      body: params.toString(),
    })
  }

  return { request, postJson, postForm }
}

// 在 seam 出口兜底净化错误信息：即使某个 adapter 意外把配置里的 secret 字段（含 URL 编码形式）
// 或 URL 拼进 error，也不会穿过 send() 写进日志。
function sanitizeError(error, channelName, config) {
  let text = typeof error === "string" && error.trim() ? error.trim() : "channel failed"
  if (config && typeof config === "object") {
    for (const key of secretFieldKeys(channelName)) {
      const secret = config[key]
      if (typeof secret !== "string" || secret.length === 0) continue
      if (text.includes(secret)) text = text.split(secret).join("[redacted]")
      const encoded = encodeURIComponent(secret)
      if (encoded !== secret && text.includes(encoded)) text = text.split(encoded).join("[redacted]")
    }
  }
  text = text.replace(/https?:\/\/\S+/gi, "[redacted-url]")
  return text.slice(0, 120)
}

// 企业微信纯文本消息（msgtype: text）：微信里也能直接显示，不用 markdown。
async function sendWecom(config, message, ctx) {
  const content = cutBytes(plainText(message), WECOM_BYTES)
  const res = await ctx.postJson(config.webhook, { msgtype: "text", text: { content } })
  if (!res.ok) return res
  if (typeof res.data?.errcode !== "number") return { ok: false, error: "invalid response" }
  return res.data.errcode === 0 ? { ok: true } : { ok: false, error: `errcode ${res.data.errcode}` }
}

function ntfyPriority(config, kind) {
  const fixed = Number(config.priority)
  if (Number.isInteger(fixed) && fixed >= 1 && fixed <= 5) return fixed
  if (URGENT_KINDS.has(kind)) return 4
  if (LOW_KINDS.has(kind)) return 2
  return 3
}

function ntfyTags(message) {
  const tags = [NTFY_TAGS[message.kind] ?? "bell"]
  if (typeof message.agent === "string" && /^[a-z0-9_-]+$/i.test(message.agent)) {
    tags.push(message.agent.toLowerCase())
  }
  return tags
}

// ntfy JSON 发布：向服务根地址 POST JSON，避免 HTTP header 无法承载中文/UTF-8 标题的问题。
async function sendNtfy(config, message, ctx) {
  const url = trimSlash(config.server || DEFAULT_NTFY_SERVER)
  const headers = config.token ? { authorization: `Bearer ${config.token}` } : {}
  const payload = {
    topic: config.topic,
    title: cutBytes(message.title, TITLE_BYTES),
    message: cutBytes(fallbackBody(message), NTFY_BODY_BYTES),
    priority: ntfyPriority(config, message.kind),
    tags: ntfyTags(message),
  }
  const res = await ctx.postJson(url, payload, { headers })
  if (!res.ok) return res
  if (!res.data || typeof res.data !== "object" || Array.isArray(res.data)) {
    return { ok: false, error: "invalid response" }
  }
  return { ok: true }
}

// Bark v2 JSON 推送：POST <server>/push，device_key 放在请求体里，不暴露在 URL 路径中。
async function sendBark(config, message, ctx) {
  const url = `${trimSlash(config.server || DEFAULT_BARK_SERVER)}/push`
  const payload = {
    device_key: config.key,
    title: cutBytes(`${message.emoji} ${message.title}`, TITLE_BYTES),
    body: cutBytes(fallbackBody(message), BARK_BODY_BYTES),
  }
  if (config.group) payload.group = config.group
  if (config.sound) payload.sound = config.sound
  if (URGENT_KINDS.has(message.kind)) payload.level = "timeSensitive"
  const res = await ctx.postJson(url, payload)
  if (!res.ok) return res
  if (typeof res.data?.code !== "number") return { ok: false, error: "invalid response" }
  return res.data.code === 200 ? { ok: true } : { ok: false, error: `code ${res.data.code}` }
}

// Gotify：POST <server>/message，凭据走 X-Gotify-Key 请求头，不拼进查询参数。
async function sendGotify(config, message, ctx) {
  const url = `${trimSlash(config.server)}/message`
  const priority = typeof config.priority === "number" && Number.isFinite(config.priority)
    ? Math.max(0, Math.min(10, Math.trunc(config.priority)))
    : 5
  const payload = {
    title: cutBytes(`${message.emoji} ${message.title}`, TITLE_BYTES),
    message: cutBytes(fallbackBody(message), GOTIFY_BODY_BYTES),
    priority,
  }
  const res = await ctx.postJson(url, payload, { headers: { "x-gotify-key": config.token } })
  if (!res.ok) return res
  if (!res.data || typeof res.data !== "object" || Array.isArray(res.data) || !("id" in res.data)) {
    return { ok: false, error: "invalid response" }
  }
  return { ok: true }
}

// Server酱：按 SendKey 前缀自动路由至 Server酱³（sctp<uid>t…）或 Turbo（SCT…）。
export function serverChanUrl(key) {
  const raw = String(key ?? "").trim()
  const v3 = raw.match(/^(?:sctp|SCTP)(\d+)[tT]/)
  const encoded = encodeURIComponent(raw)
  return v3
    ? `https://${v3[1]}.push.ft07.com/send/${encoded}.send`
    : `https://sctapi.ftqq.com/${encoded}.send`
}

async function sendServerChan(config, message, ctx) {
  const url = serverChanUrl(config.key)
  const res = await ctx.postForm(url, {
    title: cutBytes(`${message.emoji} ${message.title}`, TITLE_BYTES),
    desp: cutBytes(fallbackBody(message), SERVERCHAN_BODY_BYTES),
  })
  if (!res.ok) return res
  if (typeof res.data?.code === "number") {
    return res.data.code === 0 ? { ok: true } : { ok: false, error: `code ${res.data.code}` }
  }
  if (typeof res.data?.errno === "number") {
    return res.data.errno === 0 ? { ok: true } : { ok: false, error: `errno ${res.data.errno}` }
  }
  return { ok: false, error: "invalid response" }
}

// Slack Incoming Webhook：成功时返回 HTTP 200 纯文本 "ok"（非 JSON），必须禁用 JSON 解析。
async function sendSlack(config, message, ctx) {
  const text = cutBytes(plainText(message), SLACK_TEXT_BYTES)
  const res = await ctx.postJson(config.webhook, { text }, { parseJson: false })
  return res.ok ? { ok: true } : res
}

// 自定义 Webhook：POST 稳定结构化事件 JSON（v1），支持可选认证头，接受任意 2xx 响应。
async function sendWebhook(config, message, ctx) {
  const headers = {}
  if (config.headerValue) {
    const name = String(config.headerName || "Authorization").trim()
    if (name && !FORBIDDEN_HEADERS.has(name.toLowerCase())) {
      headers[name] = config.headerValue
    }
  }
  const payload = {
    version: 1,
    sentAt: new Date(now()).toISOString(),
    kind: message.kind ?? "",
    source: message.source ?? "",
    lang: message.lang ?? "",
    emoji: message.emoji ?? "",
    title: message.title ?? "",
    body: message.body ?? "",
    agent: message.agent ?? "",
    agentName: message.agentName ?? "",
    kindLabel: message.kindLabel ?? "",
    project: message.project ?? "",
    cwd: message.cwd ?? "",
    origin: message.origin ?? "",
    originLabel: message.originLabel ?? "",
    model: message.model ?? "",
    tool: message.tool ?? "",
    durationMs: message.durationMs ?? null,
    text: message.text ?? "",
    account: message.account ?? null,
  }
  const res = await ctx.postJson(config.url, payload, { headers, parseJson: false })
  return res.ok ? { ok: true } : res
}

const builtinAdapters = new Map([
  ["toast", (config, message) => toast(message, config)],
  ["wecom", sendWecom],
  ["ntfy", sendNtfy],
  ["bark", sendBark],
  ["gotify", sendGotify],
  ["serverchan", sendServerChan],
  ["slack", sendSlack],
  ["webhook", sendWebhook],
])
const adapters = new Map(builtinAdapters)

export const registeredChannels = () => [...adapters.keys()]

// 注册自定义或测试渠道 adapter；传 undefined 则注销（内置渠道恢复默认实现）。
export function registerChannel(name, adapter) {
  if (adapter === undefined) {
    if (builtinAdapters.has(name)) adapters.set(name, builtinAdapters.get(name))
    else adapters.delete(name)
    return
  }
  adapters.set(name, adapter)
}

// 测试用：替换或恢复某个渠道的发送 adapter；传 undefined 恢复。
export const setChannel = (name, fn) => registerChannel(name, fn)

export async function send(name, config, message, opts) {
  const adapter = adapters.get(name)
  if (!adapter) return { ok: false, error: "unknown channel" }
  const ctx = createTransport(opts)
  try {
    const result = await adapter(config, message, ctx)
    if (result?.ok === true) return { ok: true }
    return { ok: false, error: sanitizeError(result?.error, name, config) }
  } catch {
    return { ok: false, error: "channel failed" }
  }
}
