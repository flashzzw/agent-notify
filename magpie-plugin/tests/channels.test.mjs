// 第一批扩展推送渠道（ntfy / Bark / Gotify / Server酱 / Slack / 自定义 Webhook）测试：
// 覆盖共享 Schema 校验与归一化、受控 HTTP 传输与协议报文、凭据脱敏、真实本地 HTTP
// loopback 并发扇出与单渠道故障隔离，以及无网络沙箱配置页交互。
import { afterEach, beforeEach, expect, test } from "bun:test"
import { mkdtempSync, readFileSync, rmSync } from "node:fs"
import { createServer } from "node:http"
import { tmpdir } from "node:os"
import { join } from "node:path"
import vm from "node:vm"
import { setClock } from "../clock.mjs"
import { send, setChannel, registerChannel, registeredChannels, serverChanUrl } from "../channels.mjs"
import { emit, settled, reset as resetHub } from "../hub.mjs"
import { build, buildSignIn } from "../message.mjs"
import { options, activeChannels, validateChannel, CHANNEL_SCHEMAS } from "../options.mjs"

const ALL_CHANNELS = ["toast", "wecom", "ntfy", "bark", "gotify", "serverchan", "slack", "webhook"]

function restoreChannels() {
  for (const name of ALL_CHANNELS) setChannel(name)
}

beforeEach(() => {
  restoreChannels()
  setClock(() => Date.UTC(2026, 3, 10, 8, 30, 0))
  resetHub()
})

afterEach(() => {
  restoreChannels()
  setClock()
  resetHub()
})

// ---- Schema 校验与归一化 ----
test("8 个内置渠道在 schema、注册表与默认选项中完整对齐", () => {
  expect(CHANNEL_SCHEMAS.map((s) => s.id)).toEqual(ALL_CHANNELS)
  expect(registeredChannels()).toEqual(ALL_CHANNELS)
  const o = options(undefined)
  expect(activeChannels(o)).toEqual(["toast"])
  expect(o.channels.ntfy).toEqual({ enabled: false, topic: "", server: "", token: "", priority: "auto" })
  expect(o.channels.bark).toEqual({ enabled: false, key: "", server: "", group: "", sound: "" })
  expect(o.channels.gotify).toEqual({ enabled: false, server: "", token: "", priority: 5 })
  expect(o.channels.serverchan).toEqual({ enabled: false, key: "" })
  expect(o.channels.slack).toEqual({ enabled: false, webhook: "" })
  expect(o.channels.webhook).toEqual({ enabled: false, url: "", headerName: "", headerValue: "" })
})

test("ntfy 校验与归一化：topic 格式、可选 server、priority 枚举", () => {
  expect(validateChannel("ntfy", { topic: "agent_notify-1", server: "", token: "tk_abc", priority: "auto" })).toMatchObject({ ok: true })
  expect(validateChannel("ntfy", { topic: "demo", server: "https://ntfy.example.com/sub", priority: "4" })).toMatchObject({ ok: true })
  expect(validateChannel("ntfy", { topic: "" })).toMatchObject({ ok: false, reason: "missing", field: "topic" })
  expect(validateChannel("ntfy", { topic: "../secret" })).toMatchObject({ ok: false, reason: "invalid", field: "topic" })
  expect(validateChannel("ntfy", { topic: "a".repeat(65) })).toMatchObject({ ok: false, reason: "invalid", field: "topic" })
  expect(validateChannel("ntfy", { topic: "ok", server: "https://ntfy.example.com/?a=1" })).toMatchObject({ ok: false, reason: "invalid", field: "server" })
  expect(validateChannel("ntfy", { topic: "ok", server: "ftp://ntfy.example.com" })).toMatchObject({ ok: false, reason: "invalid", field: "server" })
  expect(validateChannel("ntfy", { topic: "ok", token: "bad\nline" })).toMatchObject({ ok: false, reason: "invalid", field: "token" })
  expect(validateChannel("ntfy", { topic: "ok", priority: "9" })).toMatchObject({ ok: false, reason: "invalid", field: "priority" })

  const normNum = options({ channels: { ntfy: { enabled: true, topic: "  dev-alerts ", priority: 4 } } })
  expect(normNum.channels.ntfy.topic).toBe("dev-alerts")
  expect(normNum.channels.ntfy.priority).toBe("4")
  expect(activeChannels(normNum)).toContain("ntfy")

  const normBad = options({ channels: { ntfy: { enabled: true, topic: "ok", priority: "bogus" } } })
  expect(normBad.channels.ntfy.priority).toBe("auto")
})

test("Bark 校验：拒绝完整 URL 或空白作为 Device Key，拒绝带查询串的 server", () => {
  expect(validateChannel("bark", { key: "Abc123_XYZ", server: "", group: "Agents", sound: "bell" })).toMatchObject({ ok: true })
  expect(validateChannel("bark", { key: "Abc123", server: "http://127.0.0.1:8080" })).toMatchObject({ ok: true })
  expect(validateChannel("bark", { key: "" })).toMatchObject({ ok: false, reason: "missing", field: "key" })
  expect(validateChannel("bark", { key: "https://api.day.app/Abc123" })).toMatchObject({ ok: false, reason: "invalid", field: "key" })
  expect(validateChannel("bark", { key: "abc def" })).toMatchObject({ ok: false, reason: "invalid", field: "key" })
  expect(validateChannel("bark", { key: "Abc123", server: "https://api.day.app/?k=1" })).toMatchObject({ ok: false, reason: "invalid", field: "server" })
})

test("Gotify 校验与归一化：priority 允许 0 且空值回到默认 5", () => {
  expect(validateChannel("gotify", { server: "https://gotify.example.com", token: "A1b2C3", priority: 0 })).toMatchObject({ ok: true })
  expect(validateChannel("gotify", { server: "", token: "A1b2" })).toMatchObject({ ok: false, reason: "missing", field: "server" })
  expect(validateChannel("gotify", { server: "https://gotify.example.com?token=leak", token: "A1b2" })).toMatchObject({ ok: false, reason: "invalid", field: "server" })
  expect(validateChannel("gotify", { server: "https://gotify.example.com", token: "" })).toMatchObject({ ok: false, reason: "missing", field: "token" })
  expect(validateChannel("gotify", { server: "https://gotify.example.com", token: "bad token" })).toMatchObject({ ok: false, reason: "invalid", field: "token" })
  expect(validateChannel("gotify", { server: "https://gotify.example.com", token: "A1b2", priority: 11 })).toMatchObject({ ok: false, reason: "invalid", field: "priority" })

  expect(options({ channels: { gotify: { enabled: true, server: "https://g.test", token: "T1", priority: 0 } } }).channels.gotify.priority).toBe(0)
  expect(options({ channels: { gotify: { enabled: true, server: "https://g.test", token: "T1", priority: "" } } }).channels.gotify.priority).toBe(5)
  expect(options({ channels: { gotify: { enabled: true, server: "https://g.test", token: "T1", priority: null } } }).channels.gotify.priority).toBe(5)
  expect(options({ channels: { gotify: { enabled: true, server: "https://g.test", token: "T1", priority: 99 } } }).channels.gotify.priority).toBe(10)
})

test("Server酱校验：兼容 Turbo（SCT…）与 Server酱³（sctp<uid>t…），拒绝非法前缀", () => {
  expect(validateChannel("serverchan", { key: "SCT123456Tabcdef" })).toMatchObject({ ok: true })
  expect(validateChannel("serverchan", { key: "sctp12345tAbCdEf_1" })).toMatchObject({ ok: true })
  expect(validateChannel("serverchan", { key: "SCTP99Txyz" })).toMatchObject({ ok: true })
  expect(validateChannel("serverchan", { key: "" })).toMatchObject({ ok: false, reason: "missing", field: "key" })
  expect(validateChannel("serverchan", { key: "random-key" })).toMatchObject({ ok: false, reason: "invalid", field: "key" })
  expect(validateChannel("serverchan", { key: "sctp12345" })).toMatchObject({ ok: false, reason: "invalid", field: "key" })
  expect(validateChannel("serverchan", { key: "SCTP12345" })).toMatchObject({ ok: false, reason: "invalid", field: "key" })
  expect(validateChannel("serverchan", { key: "sct12345" })).toMatchObject({ ok: false, reason: "invalid", field: "key" })
  expect(validateChannel("serverchan", { key: "SCT123/../../evil" })).toMatchObject({ ok: false, reason: "invalid", field: "key" })
  expect(serverChanUrl("SCT123abc")).toBe("https://sctapi.ftqq.com/SCT123abc.send")
  expect(serverChanUrl("sctp9876tMyKey")).toBe("https://9876.push.ft07.com/send/sctp9876tMyKey.send")
  expect(serverChanUrl("SCTP99Txyz")).toBe("https://99.push.ft07.com/send/SCTP99Txyz.send")
})

test("Slack 校验：只接受 hooks.slack.com/services/… 与本机回环 HTTP", () => {
  expect(validateChannel("slack", { webhook: "https://hooks.slack.com/services/T000/B000/XXXX" })).toMatchObject({ ok: true })
  expect(validateChannel("slack", { webhook: "http://127.0.0.1:8787/slack" })).toMatchObject({ ok: true })
  expect(validateChannel("slack", { webhook: "" })).toMatchObject({ ok: false, reason: "missing", field: "webhook" })
  expect(validateChannel("slack", { webhook: "https://hooks.slack.com/services/" })).toMatchObject({ ok: false, reason: "invalid", field: "webhook" })
  expect(validateChannel("slack", { webhook: "http://hooks.slack.com/services/T/B/X" })).toMatchObject({ ok: false, reason: "invalid", field: "webhook" })
  expect(validateChannel("slack", { webhook: "https://evil.example/services/T/B/X" })).toMatchObject({ ok: false, reason: "invalid", field: "webhook" })
  expect(validateChannel("slack", { webhook: "https://u:p@hooks.slack.com/services/T/B/X" })).toMatchObject({ ok: false, reason: "invalid", field: "webhook" })
})

test("自定义 Webhook 校验：合法 URL 与禁止覆盖保留 HTTP 请求头", () => {
  expect(validateChannel("webhook", { url: "https://example.com/hook?env=dev", headerName: "X-Webhook-Token", headerValue: "secret" })).toMatchObject({ ok: true })
  expect(validateChannel("webhook", { url: "http://127.0.0.1:3000/events", headerName: "", headerValue: "Bearer abc" })).toMatchObject({ ok: true })
  expect(validateChannel("webhook", { url: "" })).toMatchObject({ ok: false, reason: "missing", field: "url" })
  expect(validateChannel("webhook", { url: "javascript:alert(1)" })).toMatchObject({ ok: false, reason: "invalid", field: "url" })
  expect(validateChannel("webhook", { url: "https://u:p@example.com/hook" })).toMatchObject({ ok: false, reason: "invalid", field: "url" })
  for (const forbidden of ["Host", "Content-Type", "content-length", "Transfer-Encoding", "Connection"]) {
    expect(validateChannel("webhook", { url: "https://example.com/hook", headerName: forbidden })).toMatchObject({ ok: false, reason: "invalid", field: "headerName" })
  }
  expect(validateChannel("webhook", { url: "https://example.com/hook", headerName: "Bad Header" })).toMatchObject({ ok: false, reason: "invalid", field: "headerName" })
  expect(validateChannel("webhook", { url: "https://example.com/hook", headerValue: "bad\r\nvalue" })).toMatchObject({ ok: false, reason: "invalid", field: "headerValue" })
})

// ---- Fake fetch 协议与错误分类 ----
test("ntfy：JSON 发布支持中文标题、按事件自动优先级、可选 Bearer 令牌与字节截断", async () => {
  const calls = []
  const fakeFetch = async (url, init) => {
    calls.push({ url: String(url), init, body: JSON.parse(init.body) })
    return Response.json({ id: "msg_1", event: "message" })
  }

  const urgent = build({ source: "hook", agent: "claude", kind: "permission_required", cwd: "/w/app", tool: "Bash" }, options({}))
  expect(await send("ntfy", { topic: "dev-topic", server: "", token: "tk_secret", priority: "auto" }, urgent, { fetch: fakeFetch })).toEqual({ ok: true })
  expect(calls[0].url).toBe("https://ntfy.sh")
  expect(calls[0].init.headers.authorization).toBe("Bearer tk_secret")
  expect(calls[0].body).toEqual({
    topic: "dev-topic",
    title: "Claude Code 等待授权 · app",
    message: "工具：Bash",
    priority: 4,
    tags: ["bell", "claude"],
  })

  const done = build({ source: "gateway", agent: "codex", kind: "run_completed", cwd: "/w/app", text: "汉".repeat(1800) }, options({ maxTextLength: 2000 }))
  expect(await send("ntfy", { topic: "dev-topic", server: "https://push.local/ntfy/", token: "", priority: "5" }, done, { fetch: fakeFetch })).toEqual({ ok: true })
  expect(calls[1].url).toBe("https://push.local/ntfy")
  expect(calls[1].init.headers.authorization).toBeUndefined()
  expect(calls[1].body.priority).toBe(5)
  expect(calls[1].body.tags).toEqual(["white_check_mark", "codex"])
  expect(Buffer.byteLength(calls[1].body.message, "utf8")).toBeLessThanOrEqual(3800)
  expect(calls[1].body.message.endsWith("…")).toBe(true)
  expect(calls[1].body.message).not.toContain("�")

  // 低优先级事件与错误分类
  const interrupted = build({ agent: "codex", kind: "run_interrupted" }, options({}))
  expect(await send("ntfy", { topic: "t", priority: "auto" }, interrupted, { fetch: fakeFetch })).toEqual({ ok: true })
  expect(calls[2].body.priority).toBe(2)
  expect(calls[2].body.message).toBe(interrupted.title)

  expect(await send("ntfy", { topic: "t" }, urgent, { fetch: async () => new Response("<html>login</html>", { status: 200 }) })).toEqual({ ok: false, error: "invalid response" })
  expect(await send("ntfy", { topic: "t" }, urgent, { fetch: async () => new Response("", { status: 403 }) })).toEqual({ ok: false, error: "http 403" })
})

test("Bark：POST /push JSON 传 device_key、紧急事件加 timeSensitive、不泄露错误详情", async () => {
  const calls = []
  const fakeFetch = async (url, init) => {
    calls.push({ url: String(url), init, body: JSON.parse(init.body) })
    return Response.json({ code: 200, message: "success" })
  }

  const failed = build({ agent: "omo", kind: "run_failed", cwd: "/w/proj", ms: 4000, text: "exit 1" }, options({}))
  expect(await send("bark", { key: "devKeySecret", server: "", group: "Agent Notify", sound: "alarm" }, failed, { fetch: fakeFetch })).toEqual({ ok: true })
  expect(calls[0].url).toBe("https://api.day.app/push")
  expect(calls[0].url).not.toContain("devKeySecret")
  expect(calls[0].body).toEqual({
    device_key: "devKeySecret",
    title: "❌ Oh My OpenCode 失败 · proj",
    body: "用时 4 秒\n\nexit 1",
    group: "Agent Notify",
    sound: "alarm",
    level: "timeSensitive",
  })

  const done = build({ agent: "claude", kind: "run_completed", text: "字".repeat(1600) }, options({ maxTextLength: 2000 }))
  expect(await send("bark", { key: "k", server: "http://127.0.0.1:8080/", group: "", sound: "" }, done, { fetch: fakeFetch })).toEqual({ ok: true })
  expect(calls[1].url).toBe("http://127.0.0.1:8080/push")
  expect(calls[1].body.group).toBeUndefined()
  expect(calls[1].body.sound).toBeUndefined()
  expect(calls[1].body.level).toBeUndefined()
  expect(Buffer.byteLength(calls[1].body.body, "utf8")).toBeLessThanOrEqual(3200)

  const errRes = await send("bark", { key: "devKeySecret" }, failed, {
    fetch: async () => Response.json({ code: 400, message: "invalid device_key devKeySecret" }),
  })
  expect(errRes).toEqual({ ok: false, error: "code 400" })
})

test("Gotify：凭据走 X-Gotify-Key 请求头、保留 priority 0、校验响应 id", async () => {
  const calls = []
  const fakeFetch = async (url, init) => {
    calls.push({ url: String(url), init, body: JSON.parse(init.body) })
    return Response.json({ id: 42, appid: 1, title: "ok" })
  }

  const m = build({ agent: "claude", kind: "run_completed", cwd: "/w/app", ms: 2000, text: "done" }, options({}))
  expect(await send("gotify", { server: "https://gotify.local/", token: "AppTokSecret", priority: 0 }, m, { fetch: fakeFetch })).toEqual({ ok: true })
  expect(calls[0].url).toBe("https://gotify.local/message")
  expect(calls[0].url).not.toContain("AppTokSecret")
  expect(calls[0].init.headers["x-gotify-key"]).toBe("AppTokSecret")
  expect(calls[0].body).toEqual({
    title: "✅ Claude Code 完成 · app",
    message: "用时 2 秒\n\ndone",
    priority: 0,
  })

  expect(await send("gotify", { server: "https://gotify.local", token: "T" }, m, {
    fetch: async () => Response.json({ ok: true }),
  })).toEqual({ ok: false, error: "invalid response" })
  expect(await send("gotify", { server: "https://gotify.local", token: "T" }, m, {
    fetch: async () => new Response("Unauthorized", { status: 401 }),
  })).toEqual({ ok: false, error: "http 401" })
})

test("Server酱：Turbo 与 Server酱³ 自动路由、x-www-form-urlencoded 表单提交与状态码判断", async () => {
  const calls = []
  const fakeFetch = async (url, init) => {
    calls.push({ url: String(url), init, form: Object.fromEntries(new URLSearchParams(init.body)) })
    return Response.json({ code: 0, message: "", data: { pushid: "1" } })
  }

  const m = build({ agent: "codex", kind: "input_required", cwd: "/w/repo", text: "请选择部署环境" }, options({}))
  expect(await send("serverchan", { key: "SCT1000Tabc" }, m, { fetch: fakeFetch })).toEqual({ ok: true })
  expect(calls[0].url).toBe("https://sctapi.ftqq.com/SCT1000Tabc.send")
  expect(calls[0].init.headers["content-type"]).toContain("application/x-www-form-urlencoded")
  expect(calls[0].form).toEqual({
    title: "⌨️ Codex 等待输入 · repo",
    desp: "请选择部署环境",
  })

  expect(await send("serverchan", { key: "sctp7788tSecretKey" }, m, { fetch: fakeFetch })).toEqual({ ok: true })
  expect(calls[1].url).toBe("https://7788.push.ft07.com/send/sctp7788tSecretKey.send")

  // 兼容旧版 errno: 0 与业务错误码
  expect(await send("serverchan", { key: "SCT1" }, m, { fetch: async () => Response.json({ errno: 0 }) })).toEqual({ ok: true })
  expect(await send("serverchan", { key: "SCT1" }, m, { fetch: async () => Response.json({ code: 40001, message: "bad key SCT1" }) })).toEqual({ ok: false, error: "code 40001" })
  expect(await send("serverchan", { key: "SCT1" }, m, { fetch: async () => new Response("not-json", { status: 200 }) })).toEqual({ ok: false, error: "invalid response" })
})

test("Slack Incoming Webhook：接收 HTTP 200 纯文本 ok 判定成功，非 2xx 返回状态码", async () => {
  const calls = []
  const hook = "https://hooks.slack.com/services/T111/B222/SecretToken"
  const fakeFetch = async (url, init) => {
    calls.push({ url: String(url), init, body: JSON.parse(init.body) })
    return new Response("ok", { status: 200, headers: { "content-type": "text/plain" } })
  }

  const m = build({ agent: "claude", kind: "run_completed", cwd: "/w/app", origin: "windows", ms: 60_000, text: "已修复" }, options({}))
  expect(await send("slack", { webhook: hook }, m, { fetch: fakeFetch })).toEqual({ ok: true })
  expect(calls[0].url).toBe(hook)
  expect(calls[0].body).toEqual({ text: "✅ Claude Code 完成 · app\n用时 1 分钟\n来源：Windows\n\n已修复" })

  expect(await send("slack", { webhook: hook }, m, { fetch: async () => new Response("invalid_token", { status: 403 }) })).toEqual({ ok: false, error: "http 403" })
  expect(await send("slack", { webhook: hook }, m, { fetch: async () => { const e = new Error("t"); e.name = "TimeoutError"; throw e } })).toEqual({ ok: false, error: "timeout" })
})

test("自定义 Webhook：发送 v1 结构化 JSON、支持默认/自定义认证头、阻止覆盖 Content-Type、接受 204", async () => {
  const calls = []
  const fakeFetch = async (url, init) => {
    calls.push({ url: String(url), init, body: JSON.parse(init.body) })
    return new Response(null, { status: 204 })
  }

  const m = build({
    source: "hook",
    agent: "claude",
    kind: "run_completed",
    cwd: "/home/me/code/demo",
    origin: "wsl:Ubuntu-24.04",
    model: "claude-opus",
    ms: 120_000,
    text: "全部通过",
  }, options({}))

  // 自定义头名
  expect(await send("webhook", {
    url: "https://hooks.example.com/agent",
    headerName: "X-Api-Key",
    headerValue: "sec-123",
  }, m, { fetch: fakeFetch })).toEqual({ ok: true })
  expect(calls[0].url).toBe("https://hooks.example.com/agent")
  expect(calls[0].init.headers["X-Api-Key"]).toBe("sec-123")
  expect(calls[0].init.headers["content-type"]).toBe("application/json; charset=utf-8")
  expect(calls[0].body).toEqual({
    version: 1,
    sentAt: "2026-04-10T08:30:00.000Z",
    kind: "run_completed",
    source: "hook",
    lang: "zh",
    emoji: "✅",
    title: "Claude Code 完成 · demo",
    body: "用时 2 分钟\n模型：claude-opus\n来源：WSL · Ubuntu-24.04\n\n全部通过",
    agent: "claude",
    agentName: "Claude Code",
    kindLabel: "完成",
    project: "demo",
    cwd: "/home/me/code/demo",
    origin: "wsl:Ubuntu-24.04",
    originLabel: "WSL · Ubuntu-24.04",
    model: "claude-opus",
    tool: "",
    durationMs: 120_000,
    text: "全部通过",
    account: null,
  })

  // 留空 headerName 默认使用 Authorization；包含账号事件载荷
  const signIn = buildSignIn({ providerName: "Claude", account: "me@example.com", state: "signed_out" }, options({}), Date.UTC(2026, 3, 10))
  expect(await send("webhook", {
    url: "https://hooks.example.com/account",
    headerName: "",
    headerValue: "Bearer tok-456",
  }, signIn, { fetch: fakeFetch })).toEqual({ ok: true })
  expect(calls[1].init.headers.Authorization).toBe("Bearer tok-456")
  expect(calls[1].body.kind).toBe("account")
  expect(calls[1].body.account).toEqual({ provider: "Claude", account: "me@example.com", state: "signed_out", days: 0 })

  // 防御性测试：即便直接传保留头名也不覆盖 Content-Type
  expect(await send("webhook", {
    url: "https://hooks.example.com/safe",
    headerName: "Content-Type",
    headerValue: "text/plain",
  }, m, { fetch: fakeFetch })).toEqual({ ok: true })
  expect(calls[2].init.headers["Content-Type"]).toBeUndefined()
  expect(calls[2].init.headers["content-type"]).toBe("application/json; charset=utf-8")
})

// ---- 出口脱敏专项 ----
test("所有新渠道的 secret 字段（含 URL 编码形式）与 URL 在 send() 出口全部脱敏", async () => {
  const m = build({ agent: "claude", kind: "test" }, options({}))
  const cases = [
    ["ntfy", { topic: "t", token: "tk_a+b/c" }, "auth failed for tk_a+b/c at https://ntfy.example/t"],
    ["bark", { key: "bark_key+1" }, "push error bark_key+1 and bark_key%2B1"],
    ["gotify", { server: "https://gotify.example", token: "gt_tok_99" }, "rejected gt_tok_99 on https://gotify.example/message"],
    ["serverchan", { key: "SCT+special" }, "failed https://sctapi.ftqq.com/SCT%2Bspecial.send with SCT+special"],
    ["slack", { webhook: "https://hooks.slack.com/services/T/B/SECRET" }, "post https://hooks.slack.com/services/T/B/SECRET failed"],
    ["webhook", { url: "https://cb.example/x?k=1", headerValue: "Bearer super-secret" }, "err Bearer super-secret -> https://cb.example/x?k=1"],
  ]

  for (const [channel, cfg, leakedMsg] of cases) {
    registerChannel(channel, async () => ({ ok: false, error: leakedMsg }))
    const res = await send(channel, cfg, m)
    expect(res.ok).toBe(false)
    for (const val of Object.values(cfg)) {
      if (typeof val === "string" && val.length > 3) {
        expect(res.error).not.toContain(val)
        expect(res.error).not.toContain(encodeURIComponent(val))
      }
    }
    expect(res.error).not.toMatch(/https?:\/\//i)
  }
})

// ---- 本地 HTTP Loopback 端到端并发扇出与故障隔离 ----
test("本地 loopback 端到端：多渠道经 hub.emit 并发真实送达，单渠道 500 不影响其余渠道", async () => {
  const received = []
  const srv = createServer(async (req, res) => {
    const chunks = []
    for await (const c of req) chunks.push(c)
    const raw = Buffer.concat(chunks).toString("utf8")
    received.push({
      method: req.method,
      url: req.url,
      headers: req.headers,
      raw,
    })
    if (req.url === "/ntfy") {
      res.writeHead(200, { "content-type": "application/json" })
      res.end(JSON.stringify({ id: "n1" }))
      return
    }
    if (req.url === "/bark/push") {
      res.writeHead(200, { "content-type": "application/json" })
      res.end(JSON.stringify({ code: 200, message: "success" }))
      return
    }
    if (req.url === "/gotify/message") {
      res.writeHead(500, { "content-type": "application/json" })
      res.end(JSON.stringify({ error: "boom" }))
      return
    }
    if (req.url === "/slack") {
      res.writeHead(200, { "content-type": "text/plain" })
      res.end("ok")
      return
    }
    if (req.url === "/webhook") {
      res.writeHead(204)
      res.end()
      return
    }
    res.writeHead(404)
    res.end()
  })

  await new Promise((resolve) => srv.listen(0, "127.0.0.1", resolve))
  const { port } = srv.address()
  const base = `http://127.0.0.1:${port}`

  const dir = mkdtempSync(join(tmpdir(), "agent-notify-loop-"))
  const logFile = join(dir, "plugin.log")
  resetHub(logFile)

  try {
    const opt = options({
      channels: {
        toast: { enabled: false },
        ntfy: { enabled: true, topic: "ci-loop", server: `${base}/ntfy`, token: "tk-loop", priority: "auto" },
        bark: { enabled: true, key: "bark-loop", server: `${base}/bark`, group: "Loop" },
        gotify: { enabled: true, server: `${base}/gotify`, token: "gt-loop", priority: 7 },
        slack: { enabled: true, webhook: `${base}/slack` },
        webhook: { enabled: true, url: `${base}/webhook`, headerName: "X-Loop-Auth", headerValue: "v1-secret" },
      },
    })

    const out = emit({
      source: "hook",
      agent: "claude",
      kind: "run_completed",
      session: "loop-s1",
      cwd: "/w/loop-demo",
      origin: "wsl:Ubuntu-24.04",
      ms: 5000,
      text: "loopback ok",
    }, opt)
    await settled()

    expect(out).toEqual({ sent: true })
    expect(received.map((r) => r.url).sort()).toEqual(["/bark/push", "/gotify/message", "/ntfy", "/slack", "/webhook"])

    // 验证日志记录各渠道结果（含单渠道 500 错误）且绝不泄露任何凭据或正文
    const log = readFileSync(logFile, "utf8")
    expect(log).toContain("ntfy=ok")
    expect(log).toContain("bark=ok")
    expect(log).toContain("gotify=error(http 500)")
    expect(log).toContain("slack=ok")
    expect(log).toContain("webhook=ok")
    for (const secret of ["tk-loop", "bark-loop", "gt-loop", "v1-secret", "loopback ok", "127.0.0.1"]) {
      expect(log).not.toContain(secret)
    }

    const gotNtfy = received.find((r) => r.url === "/ntfy")
    expect(gotNtfy.headers.authorization).toBe("Bearer tk-loop")
    expect(JSON.parse(gotNtfy.raw).topic).toBe("ci-loop")

    const gotBark = received.find((r) => r.url === "/bark/push")
    expect(JSON.parse(gotBark.raw)).toMatchObject({ device_key: "bark-loop", group: "Loop" })

    const gotGotify = received.find((r) => r.url === "/gotify/message")
    expect(gotGotify.headers["x-gotify-key"]).toBe("gt-loop")

    const gotSlack = received.find((r) => r.url === "/slack")
    expect(JSON.parse(gotSlack.raw).text).toContain("Claude Code 完成 · loop-demo")

    const gotWebhook = received.find((r) => r.url === "/webhook")
    expect(gotWebhook.headers["x-loop-auth"]).toBe("v1-secret")
    expect(JSON.parse(gotWebhook.raw)).toMatchObject({
      version: 1,
      sentAt: "2026-04-10T08:30:00.000Z",
      kind: "run_completed",
      project: "loop-demo",
    })
  } finally {
    await new Promise((resolve) => srv.close(resolve))
    rmSync(dir, { recursive: true, force: true })
  }
})

// ---- 沙箱配置页 VM 测试（新渠道表单控件与校验） ----
function makeNode(tag) {
  const listeners = new Map()
  const attrs = new Map()
  return {
    tagName: tag.toUpperCase(),
    className: "",
    id: "",
    type: "",
    value: "",
    placeholder: "",
    selected: false,
    disabled: false,
    hidden: false,
    style: {},
    children: [],
    _text: "",
    get textContent() {
      return this.children.length ? this._text + this.children.map((c) => c.textContent).join("") : this._text
    },
    set textContent(v) {
      this._text = String(v ?? "")
      if (this._text === "") this.children = []
    },
    appendChild(child) { this.children.push(child); return child },
    append(...kids) { for (const k of kids) this.children.push(k) },
    setAttribute(k, v) { attrs.set(k, String(v)) },
    getAttribute(k) { return attrs.get(k) ?? null },
    addEventListener(ev, fn) {
      const list = listeners.get(ev) ?? []
      list.push(fn)
      listeners.set(ev, list)
    },
    dispatch(ev) { for (const fn of listeners.get(ev) ?? []) fn({ target: this }) },
    findAll(pred, out = []) {
      if (pred(this)) out.push(this)
      for (const c of this.children) c.findAll(pred, out)
      return out
    },
  }
}

async function mountPage(initialOptions, initialTheme = { lang: "zh-CN" }) {
  const root = makeNode("main")
  const savedCalls = []
  let themeHandler = null
  const document = {
    documentElement: { lang: "zh" },
    getElementById: (id) => (id === "root" ? root : null),
    createElement: (tag) => makeNode(tag),
  }
  const window = {
    URL,
    magpie: {
      ready: Promise.resolve(initialTheme),
      onTheme: (fn) => { themeHandler = fn },
      options: {
        get: async () => structuredClone(initialOptions),
        set: async (next) => { savedCalls.push(structuredClone(next)); return structuredClone(next) },
      },
    },
  }
  const ctx = vm.createContext({ window, document, URL, Object, Array, Number, String, Boolean, JSON, RegExp, Math, Promise })
  ctx.globalThis = window
  for (const file of ["../page/channels-schema.js", "../page/events-schema.js", "../page/agents-schema.js", "../page/app.js"]) {
    vm.runInContext(readFileSync(new URL(file, import.meta.url), "utf8"), ctx, { filename: file })
  }
  await new Promise((r) => setTimeout(r, 0))
  return { root, savedCalls, setTheme: (th) => themeHandler?.(th) }
}

test("配置页完整渲染 8 张渠道卡片，支持 select、number 0/空值、双语 placeholder 与新渠道校验", async () => {
  const { root, savedCalls, setTheme } = await mountPage({})

  const cards = root.findAll((n) => n.getAttribute("data-channel") !== null)
  expect(cards.map((c) => c.getAttribute("data-channel"))).toEqual(ALL_CHANNELS)

  const card = (id) => root.findAll((n) => n.getAttribute("data-channel") === id)[0]
  const switchOf = (node) => node.findAll((n) => n.getAttribute("role") === "switch")[0]
  const bodyOf = (node) => node.findAll((n) => n.className === "chan-body")[0]
  const fieldOf = (id) => root.findAll((n) => n.id === id)[0]
  const hintOf = (node) => node.findAll((n) => n.className === "hint")[0]
  const saveBtn = () => root.findAll((n) => n.tagName === "BUTTON" && n.className === "primary")[0]

  // 除 toast 外其余 7 张渠道卡初始均折叠
  for (const id of ALL_CHANNELS.slice(1)) {
    expect(bodyOf(card(id)).hidden).toBe(true)
  }

  // 1) ntfy：select 控件与 topic 校验
  switchOf(card("ntfy")).dispatch("click")
  expect(bodyOf(card("ntfy")).hidden).toBe(false)
  expect(hintOf(card("ntfy")).hidden).toBe(false)
  const topic = fieldOf("ch-ntfy-topic")
  topic.value = "../bad"
  topic.dispatch("input")
  expect(hintOf(card("ntfy")).children[0].className).toBe("warn")
  topic.value = "agent-alerts"
  topic.dispatch("input")
  expect(hintOf(card("ntfy")).hidden).toBe(true)
  const prio = fieldOf("ch-ntfy-priority")
  expect(prio.tagName).toBe("SELECT")
  expect(prio.children.map((o) => o.value)).toEqual(["auto", "5", "4", "3", "2", "1"])
  prio.value = "5"
  prio.dispatch("change")

  // 2) gotify：token 密码框，priority 输入 0 保留、清空回到 5
  switchOf(card("gotify")).dispatch("click")
  expect(fieldOf("ch-gotify-token").type).toBe("password")
  fieldOf("ch-gotify-server").value = "https://gotify.example.com"
  fieldOf("ch-gotify-server").dispatch("input")
  fieldOf("ch-gotify-token").value = "A123"
  fieldOf("ch-gotify-token").dispatch("input")
  const gp = fieldOf("ch-gotify-priority")
  gp.value = "0"
  gp.dispatch("input")
  expect(hintOf(card("gotify")).hidden).toBe(true)

  // 3) serverchan：双语 placeholder 与 key 校验
  switchOf(card("serverchan")).dispatch("click")
  expect(fieldOf("ch-serverchan-key").type).toBe("password")
  expect(fieldOf("ch-serverchan-key").placeholder).toContain("或")
  fieldOf("ch-serverchan-key").value = "sctp42tMyKey"
  fieldOf("ch-serverchan-key").dispatch("input")
  expect(hintOf(card("serverchan")).hidden).toBe(true)

  // 4) webhook：保留头名实时告警
  switchOf(card("webhook")).dispatch("click")
  fieldOf("ch-webhook-url").value = "https://example.com/hook"
  fieldOf("ch-webhook-url").dispatch("input")
  fieldOf("ch-webhook-headerName").value = "Content-Type"
  fieldOf("ch-webhook-headerName").dispatch("input")
  expect(hintOf(card("webhook")).hidden).toBe(false)
  expect(hintOf(card("webhook")).children[0].className).toBe("warn")
  fieldOf("ch-webhook-headerName").value = "X-Custom-Auth"
  fieldOf("ch-webhook-headerName").dispatch("input")
  fieldOf("ch-webhook-headerValue").value = "tok-xyz"
  fieldOf("ch-webhook-headerValue").dispatch("input")
  expect(hintOf(card("webhook")).hidden).toBe(true)

  // 保存并核对完整写回
  saveBtn().dispatch("click")
  await new Promise((r) => setTimeout(r, 0))
  expect(savedCalls).toHaveLength(1)
  expect(savedCalls[0].channels.ntfy).toEqual({
    enabled: true,
    topic: "agent-alerts",
    server: "",
    token: "",
    priority: "5",
  })
  expect(savedCalls[0].channels.gotify).toEqual({
    enabled: true,
    server: "https://gotify.example.com",
    token: "A123",
    priority: 0,
  })
  expect(savedCalls[0].channels.serverchan).toEqual({
    enabled: true,
    key: "sctp42tMyKey",
  })
  expect(savedCalls[0].channels.webhook).toEqual({
    enabled: true,
    url: "https://example.com/hook",
    headerName: "X-Custom-Auth",
    headerValue: "tok-xyz",
  })

  // 验证清空 gotify priority 回退默认 5
  fieldOf("ch-gotify-priority").value = ""
  fieldOf("ch-gotify-priority").dispatch("input")
  saveBtn().dispatch("click")
  await new Promise((r) => setTimeout(r, 0))
  expect(savedCalls[1].channels.gotify.priority).toBe(5)

  // 切英文：新渠道标题、select 选项与双语 placeholder 全部切英文
  setTheme({ lang: "en-US" })
  expect(card("serverchan").textContent).toContain("ServerChan")
  expect(card("webhook").textContent).toContain("Custom Webhook")
  expect(fieldOf("ch-serverchan-key").placeholder).toContain("or")
  expect(fieldOf("ch-ntfy-priority").children[0].textContent).toBe("Auto by event")
})
