// Channel 注册与受控传输 module：统一管理各渠道发送 adapter、HTTP 请求超时与
// 凭据脱敏。send() 永不抛错，只返回 { ok, error? }，并在 seam 出口兜底净化所有
// secret 字段与 URL，防止 Webhook / Token 流入日志。
import channelSchemaModule from "./page/channels-schema.js"
import { send as toast } from "./toast.mjs"

const { secretFieldKeys } = channelSchemaModule

const DEFAULT_TIMEOUT = 10_000
// 企业微信 text 消息的上限是 2048 个 UTF-8 字节
const WECOM_BYTES = 2048

// 按字节截断，不拆开一个多字节字符
function cutBytes(text, max) {
  const bytes = Buffer.from(text, "utf8")
  if (bytes.length <= max) return text
  let end = max - Buffer.byteLength("…")
  while (end > 0 && (bytes[end] & 0xc0) === 0x80) end--
  return `${bytes.subarray(0, end).toString("utf8")}…`
}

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
      headers: { "content-type": "application/json; charset=utf-8", ...(init.headers ?? {}) },
      body: JSON.stringify(payload),
    })
  }

  return { request, postJson }
}

// 在 seam 出口兜底净化错误信息：即使某个 adapter 意外把配置里的 secret 字段或 URL
// 拼进 error，也不会穿过 send() 写进日志。
function sanitizeError(error, channelName, config) {
  let text = typeof error === "string" && error.trim() ? error.trim() : "channel failed"
  if (config && typeof config === "object") {
    for (const key of secretFieldKeys(channelName)) {
      const secret = config[key]
      if (typeof secret === "string" && secret.length > 0 && text.includes(secret)) {
        text = text.split(secret).join("[redacted]")
      }
    }
  }
  text = text.replace(/https?:\/\/\S+/gi, "[redacted-url]")
  return text.slice(0, 120)
}

// 企业微信纯文本消息（msgtype: text）：微信里也能直接显示，不用 markdown。
async function sendWecom(config, message, ctx) {
  const content = cutBytes(`${message.emoji} ${message.title}${message.body ? `\n${message.body}` : ""}`, WECOM_BYTES)
  const res = await ctx.postJson(config.webhook, { msgtype: "text", text: { content } })
  if (!res.ok) return res
  if (typeof res.data?.errcode !== "number") return { ok: false, error: "invalid response" }
  return res.data.errcode === 0 ? { ok: true } : { ok: false, error: `errcode ${res.data.errcode}` }
}

const builtinAdapters = new Map([
  ["toast", (_config, message) => toast(message)],
  ["wecom", sendWecom],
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
