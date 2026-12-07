// 本插件自己的行为：选项、纯文本文案、两个渠道、hook 上报与网关事件的汇合。
// 回合判定的回归测试在 turns.upstream.test.mjs。
import { afterEach, beforeEach, expect, test } from "bun:test"
import { createHash } from "node:crypto"
import { existsSync, mkdirSync, mkdtempSync, readdirSync, readFileSync, rmSync, utimesSync, writeFileSync } from "node:fs"
import { createServer, request as httpRequest } from "node:http"
import { tmpdir } from "node:os"
import { join } from "node:path"
import vm from "node:vm"
import { onRequest, onResponse, onSignIn, reset, settled } from "../notify.hooks.mjs"
import { emit, HOOK_REPORTS_FAILURE, reset as resetHub } from "../hub.mjs"
import { options, activeChannels, CHANNEL_SCHEMAS, EVENTS, validateChannel } from "../options.mjs"
import { build, plain, cut, originOf, originLabel, resetDistro } from "../message.mjs"
import { send, setChannel, registerChannel, registeredChannels } from "../channels.mjs"
import { buildRequest as buildToastRequest, policyForEvent as toastPolicyForEvent, request as toastRequest, setRunner } from "../toast.mjs"
import { startService, parseEvent, probeHealth, PROTOCOL_VERSION, TOKEN_HEADER, WIRE_KINDS } from "../service.mjs"
import { createHostOptions, storedOptions } from "../host-options.mjs"
import { createLifecycle, stopService, PEER_POLL_MS, FOREIGN_BACKOFF_MS } from "../lifecycle.mjs"
import eventSchemaModule from "../page/events-schema.js"
import * as pluginEntry from "../index.mjs"

const HOOK = "http://127.0.0.1:9/cgi-bin/webhook/send?key=test"
const both = { channels: { toast: { enabled: true }, wecom: { enabled: true, webhook: HOOK } } }

let clock = 1_000_000
let sent = [] // { channel, m }
const minutes = (n) => { clock += n * 60_000 }
const seconds = (n) => { clock += n * 1000 }
let timers = [] // 被压住的失败通知：{ at, fn }
const fakeTimers = {
  later: (fn, ms) => { const t = { at: clock + ms, fn }; timers.push(t); return t },
  cancel: (t) => { timers = timers.filter((x) => x !== t) },
}
// 拨动时钟，触发到点的定时器，等发送落地
async function wait(ms) {
  clock += ms
  for (const t of timers.filter((x) => x.at <= clock)) { timers = timers.filter((x) => x !== t); t.fn() }
  await settled()
}

beforeEach(() => {
  clock = 1_000_000
  sent = []
  timers = []
  reset(() => clock, fakeTimers)
  resetDistro("")
  for (const name of ["toast", "wecom"]) setChannel(name, async (_c, m) => { sent.push({ channel: name, m }); return { ok: true } })
})
afterEach(() => { setChannel("toast"); setChannel("wecom"); setRunner(); reset(); resetDistro(undefined) })

const hook = (kind, extra = {}) => ({ source: "hook", agent: "claude", kind, session: "s1", cwd: "/home/me/code/demo", origin: "wsl:Ubuntu-24.04", ...extra })

// ---- 选项 ----
test("默认：开 Toast、关企业微信、四个首期事件、带回复、不限用时、中文", () => {
  const o = options(undefined)
  expect(activeChannels(o)).toEqual(["toast"])
  expect(o.events).toEqual(["permission_required", "input_required", "run_completed", "run_failed"])
  expect(o.includeText).toBe(true)
  expect(o.minSeconds).toBe(0)
  expect(o.lang).toBe("zh")
  expect(o.port).toBe(3497)
})

test("package.json 给出的示例选项与默认行为一致", () => {
  const pkg = JSON.parse(readFileSync(new URL("../package.json", import.meta.url), "utf8"))
  expect(pkg.magpie.hooks).toBe("./notify.hooks.mjs")
  expect(options(pkg.magpie.options)).toEqual(options(undefined))
})

test("渠道注册表与共享 schema 一一对齐，未知渠道和未知字段归一化后原样透传", () => {
  expect(registeredChannels()).toEqual(CHANNEL_SCHEMAS.map((s) => s.id))
  const o = options({
    channels: {
      wecom: { enabled: false, webhook: "  ", extraFlag: 1 },
      customLegacy: { enabled: true, endpoint: "https://example.com" },
    },
  })
  expect(o.channels.wecom).toEqual({ enabled: false, webhook: "", extraFlag: 1 })
  expect(o.channels.customLegacy).toEqual({ enabled: true, endpoint: "https://example.com" })
  expect(activeChannels(o)).toEqual(["toast"])
})

test("企业微信校验与 enabled 开关分离：地址缺失或非法时保留 enabled，但排除出活跃渠道", () => {
  expect(validateChannel("wecom", { webhook: "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=abc" })).toMatchObject({ ok: true })
  expect(validateChannel("wecom", { webhook: "http://127.0.0.1:9999/hook" })).toMatchObject({ ok: true })
  expect(validateChannel("wecom", { webhook: "" })).toMatchObject({ ok: false, reason: "missing", field: "webhook" })
  expect(validateChannel("wecom", { webhook: "https://qyapi.weixin.qq.com/cgi-bin/webhook/send" })).toMatchObject({ ok: false, reason: "invalid", field: "webhook" })
  expect(validateChannel("wecom", { webhook: "https://example.com/cgi-bin/webhook/send?key=abc" })).toMatchObject({ ok: false, reason: "invalid", field: "webhook" })
  expect(validateChannel("wecom", { webhook: "http://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=abc" })).toMatchObject({ ok: false, reason: "invalid", field: "webhook" })
  expect(validateChannel("wecom", { webhook: "https://user:pass@qyapi.weixin.qq.com/cgi-bin/webhook/send?key=abc" })).toMatchObject({ ok: false, reason: "invalid", field: "webhook" })

  const bad = options({ channels: { wecom: { enabled: true, webhook: "https://example.com/hook" } } })
  expect(bad.channels.wecom.enabled).toBe(true)
  expect(bad.channels.wecom.webhook).toBe("https://example.com/hook")
  expect(activeChannels(bad)).toEqual(["toast"])

  const missing = options({ channels: { wecom: { enabled: true, webhook: "" } } })
  expect(missing.channels.wecom.enabled).toBe(true)
  expect(activeChannels(missing)).toEqual(["toast"])
})

test("总开关关掉后没有任何渠道；乱填的值回到默认", () => {
  expect(activeChannels(options({ ...both, enabled: false }))).toEqual([])
  const o = options({ port: "abc", minSeconds: -5, maxTextLength: 99999, events: ["run_completed", "nope"], lang: "fr" })
  expect(o.port).toBe(3497)
  expect(o.minSeconds).toBe(0)
  expect(o.maxTextLength).toBe(2000)
  expect(o.events).toEqual(["run_completed"])
  expect(o.lang).toBe("zh")
})

// ---- 文案 ----
test("模型回复里的 markdown 标记被去掉，压成一段纯文本", () => {
  const md = "## 结果\n\n已修复 **两个** 测试，见 `src/app.ts` 和 [文档](https://example.com/doc)。\n\n- 第一项\n- 第二项\n\n```ts\nconst a = 1\n```\n> 引用一句\n\n---\n*完成*"
  expect(plain(md)).toBe("结果 已修复 两个 测试，见 src/app.ts 和 文档。 第一项 第二项 const a = 1 引用一句 完成")
})

test("不是 markdown 的符号留着：下划线变量名、乘号、单独的星号", () => {
  expect(plain("snake_case_name 和 a * b = c")).toBe("snake_case_name 和 a * b = c")
  expect(plain("__init__.py 里的 2*3*4")).toBe("__init__.py 里的 2*3*4")
  expect(plain("调用 `f(**kwargs)` 和 `g(*args)`")).toBe("调用 f(**kwargs) 和 g(*args)")
})

test("截断按码点算，不拆开表情", () => {
  expect(cut("👍👍👍👍", 2)).toBe("👍👍…")
  expect(cut("短", 5)).toBe("短")
})

test("完成通知：同时提供基准纯文本视图与完整结构化事件元数据", () => {
  const m = build({ source: "hook", agent: "claude", kind: "run_completed", cwd: "/home/me/code/demo", origin: "wsl:Ubuntu-24.04", model: "claude-opus", ms: 12 * 60_000, text: "**全部**通过" }, options({}))
  expect(m.emoji).toBe("✅")
  expect(m.title).toBe("Claude Code 完成 · demo")
  expect(m.body).toBe("用时 12 分钟\n模型：claude-opus\n来源：WSL · Ubuntu-24.04\n\n全部通过")
  expect(m).toMatchObject({
    kind: "run_completed",
    source: "hook",
    lang: "zh",
    agent: "claude",
    agentName: "Claude Code",
    kindLabel: "完成",
    project: "demo",
    cwd: "/home/me/code/demo",
    origin: "wsl:Ubuntu-24.04",
    originLabel: "WSL · Ubuntu-24.04",
    model: "claude-opus",
    tool: "",
    durationMs: 12 * 60_000,
    text: "全部通过",
    account: null,
  })
})

test("等待授权：没有用时，带工具名", () => {
  const m = build({ agent: "codex", kind: "permission_required", cwd: "C:\\work\\demo", origin: "windows", tool: "Bash", ms: 5000 }, options({}))
  expect(m.title).toBe("Codex 等待授权 · demo")
  expect(m.body).toBe("工具：Bash\n来源：Windows")
})

test("includeText 关掉后不带回复；英文文案", () => {
  const m = build({ agent: "omo", kind: "run_failed", cwd: "/w/p", origin: "linux", ms: 90_000, text: "secret" }, options({ includeText: false, lang: "en" }))
  expect(m.title).toBe("Oh My OpenCode failed · p")
  expect(m.body).toBe("took 2 min\nFrom: Linux")
})

test("来源按工作目录形态推断", () => {
  expect(originOf("C:\\Users\\me\\proj", "win32")).toBe("windows")
  expect(originOf("\\\\wsl.localhost\\Ubuntu-24.04\\home\\me", "win32")).toBe("wsl:Ubuntu-24.04")
  expect(originOf("/home/me/proj", "win32")).toBe("wsl")
  expect(originOf("/home/me/proj", "linux", { WSL_DISTRO_NAME: "Debian" })).toBe("wsl:Debian")
  expect(originOf("/home/me/proj", "linux", {})).toBe("linux")
  expect(originOf("", "win32")).toBe("")
  resetDistro("Ubuntu-24.04")
  expect(originOf("/home/me/proj", "win32")).toBe("wsl:Ubuntu-24.04")
  expect(originLabel("wsl:Ubuntu-24.04")).toBe("WSL · Ubuntu-24.04")
})

// ---- 渠道 ----
test("企业微信发的是 text 纯文本消息，不是 markdown", async () => {
  setChannel("wecom")
  const calls = []
  const fakeFetch = async (url, init) => { calls.push({ url: String(url), init }); return Response.json({ errcode: 0, errmsg: "ok" }) }
  const m = build({ agent: "claude", kind: "run_completed", cwd: "/w/demo", origin: "windows", ms: 60_000, text: "# 标题\n**好**" }, options({}))
  expect(await send("wecom", { webhook: HOOK }, m, { fetch: fakeFetch })).toEqual({ ok: true })
  expect(calls).toHaveLength(1)
  expect(calls[0].url).toBe(HOOK)
  const body = JSON.parse(calls[0].init.body)
  expect(body).toEqual({ msgtype: "text", text: { content: "✅ Claude Code 完成 · demo\n用时 1 分钟\n来源：Windows\n\n标题 好" } })
})

test("企业微信报错时不回显 Webhook 地址，且超时与非法响应有清晰错误分类", async () => {
  setChannel("wecom")
  const m = build({ agent: "claude", kind: "test" }, options({}))
  const via = (fetch) => send("wecom", { webhook: HOOK }, m, { fetch })

  expect(await via(async () => { throw new Error(`connect failed ${HOOK}`) })).toEqual({ ok: false, error: "request failed" })
  expect(await via(async () => { const e = new Error("aborted"); e.name = "TimeoutError"; throw e })).toEqual({ ok: false, error: "timeout" })
  expect(await via(async () => Response.json({ errcode: 93000, errmsg: `invalid webhook url ${HOOK}` }))).toEqual({ ok: false, error: "errcode 93000" })
  expect(await via(async () => new Response("nope", { status: 502 }))).toEqual({ ok: false, error: "http 502" })
  expect(await via(async () => new Response("not-json", { status: 200 }))).toEqual({ ok: false, error: "invalid response" })
})

test("企业微信长正文在 send 接口处按 2048 字节截断且不拆开汉字", async () => {
  setChannel("wecom")
  const calls = []
  const fakeFetch = async (_url, init) => { calls.push(JSON.parse(init.body)); return Response.json({ errcode: 0 }) }
  const m = build({ agent: "claude", kind: "run_completed", text: "汉".repeat(1000) }, options({ maxTextLength: 2000 }))
  expect(await send("wecom", { webhook: HOOK }, m, { fetch: fakeFetch })).toEqual({ ok: true })
  const content = calls[0].text.content
  expect(Buffer.byteLength(content, "utf8")).toBeLessThanOrEqual(2048)
  expect(content.endsWith("…")).toBe(true)
  expect(content).not.toContain("\uFFFD")
})

test("渠道注册表提供受控 HTTP 传输并可在 seam 出口兜底脱敏凭据", async () => {
  const calls = []
  registerChannel("fake-http", async (cfg, m, ctx) => {
    const res = await ctx.postJson(cfg.url, { kind: m.kind, agent: m.agentName, title: m.title }, {
      headers: { authorization: `Bearer ${cfg.token}` },
      parseJson: false,
    })
    return res.ok ? { ok: true } : res
  })
  registerChannel("leaky-wecom", async (cfg) => ({ ok: false, error: `failed posting to ${cfg.webhook}` }))
  try {
    const m = build({ source: "hook", agent: "codex", kind: "permission_required", cwd: "/w/app", tool: "Bash" }, options({}))
    const fakeFetch = async (url, init) => { calls.push({ url, init }); return new Response("", { status: 204 }) }
    expect(await send("fake-http", { url: "https://ntfy.example/topic", token: "tok-secret" }, m, { fetch: fakeFetch })).toEqual({ ok: true })
    expect(calls[0].url).toBe("https://ntfy.example/topic")
    expect(calls[0].init.headers.authorization).toBe("Bearer tok-secret")
    expect(JSON.parse(calls[0].init.body)).toEqual({ kind: "permission_required", agent: "Codex", title: "Codex 等待授权 · app" })

    // 即使 adapter 错误消息里意外拼进 URL 或 secret 字段，send() 出口也必须脱敏
    const leaked = await send("leaky-wecom", { webhook: HOOK }, m)
    expect(leaked.ok).toBe(false)
    expect(leaked.error).not.toContain(HOOK)
    expect(leaked.error).not.toContain("key=test")
  } finally {
    registerChannel("fake-http")
    registerChannel("leaky-wecom")
  }
})

test("Toast：文本进 XML 时转义，正文只有文字不放图片，底部一行是项目和来源，每个 Agent 有自己的通知身份", () => {
  const m = build({ agent: "codex", kind: "run_completed", cwd: "/w/a&b", origin: "wsl:Ubuntu-24.04", ms: 1000, text: "<script>1 & 2</script>\u0001" }, options({}))
  const r = toastRequest(m)
  expect(r.AppID).toBe("AgentNotify.Desktop.Codex")
  expect(r.DisplayName).toBe("Codex Notify")
  expect(r.ExpirationSeconds).toBe(300)
  // Agent 的图标只随通知身份走（顶部来源名旁的小图标），不进正文
  expect(r.IconFile).toMatch(/^[0-9a-f]{64}\.png$/)
  expect(r.Icon.length).toBeGreaterThan(0)
  expect(r.XML).not.toContain("<image")
  expect(r.XML).toContain("<text>Codex 完成 · a&amp;b</text>")
  expect(r.XML).toContain("&lt;script&gt;1 &amp; 2&lt;/script&gt;")
  expect(r.XML).not.toContain("\u0001")
  expect(r.XML).toContain('<text placement="attribution">a&amp;b · WSL · Ubuntu-24.04</text>')
  for (const [input, appID, displayName, titlePrefix] of [
    ["zcode", "AgentNotify.Desktop.ZCode", "ZCode Notify", "ZCode "],
    ["grok", "AgentNotify.Desktop.Grok", "Grok Notify", "Grok "],
    ["droid", "AgentNotify.Desktop.Droid", "Droid Notify", "Droid "],
    ["antigravity", "AgentNotify.Desktop.Antigravity", "Antigravity Notify", "Antigravity "],
    ["agy", "AgentNotify.Desktop.Antigravity", "Antigravity Notify", "Antigravity "],
  ]) {
    const req = toastRequest(build({ agent: input, kind: "run_completed", cwd: "/w/demo" }, options({})))
    expect(req.AppID).toBe(appID)
    expect(req.DisplayName).toBe(displayName)
    expect(req.IconFile).toMatch(/^[0-9a-f]{64}\.png$/)
    expect(req.Icon.length).toBeGreaterThan(0)
    expect(req.XML).toContain(`<text>${titlePrefix}完成 · demo</text>`)
  }
  const directAgy = toastRequest({ agent: "agy", kind: "run_completed", title: "Antigravity 完成", body: "done" })
  expect(directAgy.AppID).toBe("AgentNotify.Desktop.Antigravity")
  expect(directAgy.DisplayName).toBe("Antigravity Notify")
  expect(directAgy.Icon.length).toBeGreaterThan(0)
  expect(toastRequest(build({ agent: "gemini", kind: "test" }, options({}))).AppID).toBe("AgentNotify.Desktop")
})

test("Toast：按事件过期时间与 Win11 urgent opt-in 策略，空 attribution 省略且与 Go 端共享脚本/图标/事件契约", () => {
  expect(toastPolicyForEvent("permission_required")).toEqual({
    duration: "long",
    scenario: "",
    expirationSeconds: 1800,
    audioSrc: "ms-winsoundevent:Notification.Default",
  })
  expect(toastPolicyForEvent("permission_required", { urgent: true })).toEqual({
    duration: "long",
    scenario: "urgent",
    expirationSeconds: 1800,
    audioSrc: "ms-winsoundevent:Notification.Default",
  })
  expect(toastPolicyForEvent("run_completed", { urgent: true })).toEqual({
    duration: "long",
    scenario: "",
    expirationSeconds: 300,
    audioSrc: "ms-winsoundevent:Notification.Default",
  })
  expect(toastPolicyForEvent("run_failed", { urgent: true }).scenario).toBe("urgent")
  expect(toastPolicyForEvent("run_failed").expirationSeconds).toBe(900)
  expect(toastPolicyForEvent("input_required", { urgent: true }).scenario).toBe("urgent")
  expect(toastPolicyForEvent("account", { urgent: true })).toMatchObject({ scenario: "urgent", expirationSeconds: 1800 })
  expect(toastPolicyForEvent("test", { urgent: true })).toMatchObject({ scenario: "", expirationSeconds: 60 })
  expect(toastPolicyForEvent("run_interrupted").expirationSeconds).toBe(120)
  expect(toastPolicyForEvent("subagent_completed").expirationSeconds).toBe(180)
  expect(toastPolicyForEvent("tool_failed").expirationSeconds).toBe(600)

  const urgentReq = toastRequest(build({ agent: "claude", kind: "permission_required", cwd: "/w/demo", tool: "Bash" }, options({})), { urgent: true })
  expect(urgentReq.ExpirationSeconds).toBe(1800)
  expect(urgentReq.XML).toContain('<toast duration="long" scenario="urgent">')
  const normalReq = toastRequest(build({ agent: "claude", kind: "run_completed", cwd: "/w/demo" }, options({})), { urgent: true })
  expect(normalReq.ExpirationSeconds).toBe(300)
  expect(normalReq.XML).not.toContain('scenario="urgent"')

  const custom = buildToastRequest({
    agent: "claude",
    kind: "permission_required",
    title: "等待\u0000授权",
    body: "请确认\uFFFE操作",
    attribution: "   ",
    policy: { duration: "short", scenario: "urgent", expirationSeconds: 1800 },
  })
  expect(custom.ExpirationSeconds).toBe(1800)
  expect(custom.XML).toContain('<toast duration="short" scenario="urgent">')
  expect(custom.XML).toContain("<text>等待授权</text><text>请确认操作</text>")
  expect(custom.XML).not.toContain('placement="attribution"')

  // monorepo 跨端契约守卫：独立 npm 安装环境找不到上层 internal/ 时跳过
  const goPS1Url = new URL("../../internal/notify/toast.ps1", import.meta.url)
  if (!existsSync(goPS1Url)) return
  const norm = (s) => s.replace(/\r\n/g, "\n")
  const pluginPS1 = readFileSync(new URL("../toast.ps1", import.meta.url), "utf8")
  const goPS1 = readFileSync(goPS1Url, "utf8")
  expect(norm(pluginPS1)).toBe(norm(goPS1))

  const goIconsDir = new URL("../../internal/notify/icons/", import.meta.url)
  const jsIconsDir = new URL("../icons/", import.meta.url)
  const goPngs = readdirSync(goIconsDir).filter((f) => f.endsWith(".png")).sort()
  const jsPngs = readdirSync(jsIconsDir).filter((f) => f.endsWith(".png")).sort()
  expect(jsPngs).toEqual(goPngs)
  for (const name of goPngs) {
    const goHash = createHash("sha256").update(readFileSync(new URL(name, goIconsDir))).digest("hex")
    const jsHash = createHash("sha256").update(readFileSync(new URL(name, jsIconsDir))).digest("hex")
    expect(jsHash).toBe(goHash)
  }

  // 校验 Go 静态目录 internal/config/agents.go 中的每个桌面身份均与插件端完全对齐
  const agentsGo = readFileSync(new URL("../../internal/config/agents.go", import.meta.url), "utf8")
  const matches = [...agentsGo.matchAll(/ID:\s*"([^"]+)"[\s\S]*?DesktopAppSuffix:\s*"([^"]+)"[\s\S]*?DesktopName:\s*"([^"]+)"/g)]
  expect(matches.length).toBeGreaterThanOrEqual(3)
  for (const [, id, suffix, name] of matches) {
    const req = buildToastRequest({ agent: id, title: "t", body: "b" })
    expect(req.AppID).toBe(`AgentNotify.Desktop.${suffix}`)
    expect(req.DisplayName).toBe(name)
    expect(req.IconFile).toMatch(/^[0-9a-f]{64}\.png$/)
  }

  // 校验 Go 静态目录 internal/config/events.go 中每个可订阅事件的过期秒数与 urgent 标记均与插件端完全对齐
  const eventsGo = readFileSync(new URL("../../internal/config/events.go", import.meta.url), "utf8")
  const eventMatches = [...eventsGo.matchAll(/ID:\s*"([^"]+)"[\s\S]*?ToastExpirationSeconds:\s*(\d+)/g)]
  expect(eventMatches.length).toBeGreaterThanOrEqual(7)
  for (const [, id, expStr] of eventMatches) {
    if (id === "turn_started" || id === "session_start") continue
    const blockMatch = eventsGo.match(new RegExp(`ID:\\s*"${id}"[\\s\\S]*?\\},`))
    const goUrgent = blockMatch ? /ToastUrgentEligible:\s*true/.test(blockMatch[0]) : false
    const jsPolicy = toastPolicyForEvent(id, { urgent: true })
    expect(jsPolicy.expirationSeconds).toBe(Number(expStr))
    expect(jsPolicy.scenario).toBe(goUrgent ? "urgent" : "")
  }
})

test("Toast：请求以 Base64 走 stdin，命令行里只有固定脚本且透传 urgent 开关", async () => {
  setChannel("toast")
  const runs = []
  setRunner(async (file, args, input) => { runs.push({ file, args, input }); return { ok: true } })
  const m = build({ agent: "claude", kind: "permission_required", cwd: "/w/demo", tool: "Bash; rm -rf /" }, options({}))
  const r = await send("toast", { urgent: true }, m)
  if (!runs.length) { expect(r.ok).toBe(false); return } // 这台机器上没有 PowerShell
  expect(r).toEqual({ ok: true })
  expect(runs[0].args.join(" ")).not.toContain("rm -rf")
  const decoded = JSON.parse(Buffer.from(runs[0].input, "base64").toString("utf8"))
  expect(decoded.ExpirationSeconds).toBe(1800)
  expect(decoded.XML).toContain('scenario="urgent"')
  expect(decoded.XML).toContain("工具：Bash; rm -rf /")
})

// ---- hook 上报 ----
test("hook 上报的等待授权立即发到所有开启的渠道", async () => {
  expect(emit(hook("permission_required", { tool: "Bash" }), both)).toEqual({ sent: true })
  await settled()
  expect(sent.map((s) => s.channel).sort()).toEqual(["toast", "wecom"])
  expect(sent[0].m.title).toBe("Claude Code 等待授权 · demo")
  expect(sent[0].m.body).toBe("工具：Bash\n来源：WSL · Ubuntu-24.04")
})

test("turn_started 只计时；随后的完成通知带用时", async () => {
  expect(emit(hook("turn_started"), both).sent).toBe(false)
  minutes(7)
  emit(hook("run_completed", { text: "done" }), both)
  await settled()
  expect(sent).toHaveLength(2)
  expect(sent[0].m.body).toContain("用时 7 分钟")
})

test("minSeconds 只挡太短的回合，等待授权不受影响", async () => {
  const o = { ...both, minSeconds: 60 }
  emit(hook("turn_started"), o)
  seconds(20)
  expect(emit(hook("permission_required", { tool: "Edit" }), o).sent).toBe(true)
  expect(emit(hook("run_completed"), o)).toEqual({ sent: false, reason: "too short" })
  seconds(60)
  expect(emit(hook("run_completed"), o).sent).toBe(true)
})

test("没订阅的事件、被过滤的 Agent 不发；关着的渠道不发", async () => {
  expect(emit(hook("subagent_completed"), both).reason).toBe("event off")
  expect(emit(hook("tool_failed"), both).reason).toBe("event off")
  expect(emit(hook("run_completed", { agent: "codex" }), { ...both, agents: ["claude"] }).reason).toBe("agent filtered")
  expect(emit(hook("run_completed"), { enabled: false }).reason).toBe("no channel")
  emit(hook("run_completed"), {})
  await settled()
  expect(sent.map((s) => s.channel)).toEqual(["toast"])
})

test("同一条 hook 事件短时间内只发一次，内容不同或过了窗口再发", async () => {
  expect(emit(hook("permission_required", { tool: "Bash" }), both).sent).toBe(true)
  expect(emit(hook("permission_required", { tool: "Bash" }), both).reason).toBe("duplicate")
  expect(emit(hook("permission_required", { tool: "Edit" }), both).sent).toBe(true)
  seconds(11)
  expect(emit(hook("permission_required", { tool: "Bash" }), both).sent).toBe(true)
})

test("test 事件跳过事件过滤和去重", async () => {
  const o = { ...both, events: [] }
  expect(emit({ source: "hook", agent: "codex", kind: "test", origin: "windows" }, o).sent).toBe(true)
  expect(emit({ source: "hook", agent: "codex", kind: "test", origin: "windows" }, o).sent).toBe(true)
  await settled()
  expect(sent).toHaveLength(4)
  expect(sent[0].m.title).toBe("Codex 测试通知")
})

// ---- 网关与 hook 汇合 ----
const tools = [{ name: "Bash", input_schema: { type: "object" } }]
const ask = { model: "m", tools, messages: [{ role: "user", content: "fix the test" }] }
const answer = { type: "message", role: "assistant", stop_reason: "end_turn", content: [{ type: "text", text: "All **tests** pass now." }] }
const gctx = (extra = {}) => ({ protocol: "anthropic", agent: "claude", session: "sess-1", cwd: "/home/me/code/demo", origin: "local", model: "claude-opus", state: {}, options: both, ...extra })
// 与 gctx() 默认 POSIX cwd 同侧的 hook origin：Windows/WSL 下是 wsl（保留发行版名以一并验证
// originKind 归一化），非 WSL Linux（如 CI ubuntu-latest）下是 linux。
const sameSideOrigin = (cwd = "/home/me/code/demo") => {
  const inferred = originOf(cwd)
  return inferred === "wsl" ? "wsl:Ubuntu-24.04" : inferred
}

test("网关判定的完成：默认不限用时，带模型、来源和纯文本回复", async () => {
  const c = gctx()
  onRequest(ask, c)
  minutes(2)
  onResponse(answer, c)
  await settled()
  expect(sent).toHaveLength(2)
  expect(sent[0].m.title).toBe("Claude Code 完成 · demo")
  expect(sent[0].m.body).toContain("用时 2 分钟")
  expect(sent[0].m.body).toContain("模型：claude-opus")
  expect(sent[0].m.body.endsWith("All tests pass now.")).toBe(true)
})

test("某一侧的 Agent 有 hook 上报时，网关对它不再重复发完成通知", async () => {
  const c = gctx()
  const origin = sameSideOrigin(c.cwd)
  emit(hook("turn_started", { origin }), both) // 与网关同侧的 claude 装了 hook
  onRequest(ask, c)
  minutes(2)
  onResponse(answer, c)
  await settled()
  expect(sent).toHaveLength(0)
  emit(hook("run_completed", { origin, text: "ok" }), both)
  await settled()
  expect(sent).toHaveLength(2)
  // hook 事件里没有模型，从网关看到的同一目录的请求补上
  expect(sent[0].m.body).toContain("模型：claude-opus")
})

test("另一侧（Windows）的同名 Agent 没装 hook，网关照发", async () => {
  emit(hook("turn_started", { origin: sameSideOrigin() }), both)
  const c = gctx({ cwd: "C:\\work\\demo", session: "sess-win" })
  onRequest(ask, c)
  minutes(1)
  onResponse(answer, c)
  await settled()
  expect(sent).toHaveLength(2)
  expect(sent[0].m.body).toContain("来源：Windows")
})

// ---- 两个来源对同一个会话的认定 ----
// 下面这些情形都来自真实流量：网关给请求起的名字和来源，与 hook 上报的不总是一样。
const failed = (c) => onResponse(null, { ...c, success: false })

test("magpie 写进本机 Agent 的共享密钥（magpie-key）算自己的；其他具名密钥、别的设备和不明来源不算", async () => {
  for (const origin of ["gateway-key", "remote", ""]) {
    const c = gctx({ origin, session: `far-${origin}` })
    onRequest(ask, c)
    minutes(1)
    onResponse(answer, c)
  }
  await settled()
  expect(sent).toHaveLength(0)
  const c = gctx({ origin: "magpie-key", session: "own" })
  onRequest(ask, c)
  minutes(1)
  onResponse(answer, c)
  await settled()
  expect(sent).toHaveLength(2)
  expect(sent[0].m.title).toBe("Claude Code 完成 · demo")
})

test("同一个会话有 hook 上报时网关不重复发，哪怕网关给它起了别的名字（桌面版里跑的 Claude Code 是 claude-desktop）", async () => {
  emit(hook("turn_started", { session: "sess-1" }), both)
  const c = gctx({ agent: "claude-desktop", origin: "magpie-key" })
  onRequest(ask, c)
  minutes(2)
  onResponse(answer, c)
  await settled()
  expect(sent).toHaveLength(0)
  emit(hook("run_completed", { session: "sess-1", text: "ok" }), both)
  await settled()
  expect(sent).toHaveLength(2)
  expect(sent[0].m.title).toBe("Claude Code 完成 · demo")
  // 模型名按会话补，不受两边名字不同的影响
  expect(sent[0].m.body).toContain("模型：claude-opus")
  // 同一侧另一个没有 hook 上报的桌面版会话，网关照发
  const other = gctx({ agent: "claude-desktop", session: "sess-2" })
  onRequest(ask, other)
  minutes(1)
  onResponse(answer, other)
  await settled()
  expect(sent).toHaveLength(4)
  expect(sent[2].m.title).toBe("Claude Desktop 完成 · demo")
})

test("hook 不报失败的 Agent（Codex）：网关判定的失败照发，完成仍让给 hook；Claude 的失败由 hook 自己报", async () => {
  const cx = { agent: "codex", session: "cx-1" }
  emit(hook("turn_started", cx), both)
  const c = gctx({ agent: "codex", session: "cx-1" })
  onRequest(ask, c)
  minutes(1)
  failed(c)
  await wait(61_000)
  expect(sent).toHaveLength(2)
  expect(sent[0].m.title).toBe("Codex 失败 · demo")
  // 同一个会话后来正常完成：hook 会报，网关不发
  const d = gctx({ agent: "codex", session: "cx-1" })
  onRequest(ask, d)
  minutes(1)
  onResponse(answer, d)
  await settled()
  expect(sent).toHaveLength(2)
  // Claude Code 的 hook 有 StopFailure，网关的失败不再发
  emit(hook("turn_started"), both)
  const k = gctx({ session: "s1" })
  onRequest(ask, k)
  minutes(1)
  failed(k)
  await wait(61_000)
  expect(sent).toHaveLength(2)

  // Grok 与 Antigravity 的 hook 会报 run_failed：网关不再重复发失败
  for (const [ag, sess] of [["grok", "gr-1"], ["agy", "ag-1"]]) {
    emit(hook("run_completed", { agent: ag, session: sess }), both)
    await settled()
    const before = sent.length
    const g = gctx({ agent: ag, session: sess })
    onRequest(ask, g)
    minutes(1)
    failed(g)
    await wait(61_000)
    expect(sent).toHaveLength(before)
  }

  // ZCode 与 Droid 的 hook 不报回合级失败：网关判定的失败仍照发
  for (const [ag, sess, label] of [["zcode", "zc-1", "ZCode"], ["droid", "dr-1", "Droid"]]) {
    emit(hook("turn_started", { agent: ag, session: sess }), both)
    const before = sent.length
    const g = gctx({ agent: ag, session: sess })
    onRequest(ask, g)
    minutes(1)
    failed(g)
    await wait(61_000)
    expect(sent).toHaveLength(before + 2)
    expect(sent[before].m.title).toBe(`${label} 失败 · demo`)
  }
})

test("用户中断（hook 报了 run_interrupted）之后，网关压着的那次失败不发", async () => {
  const cx = { agent: "codex", session: "cx-1" }
  emit(hook("turn_started", cx), both)
  const c = gctx({ agent: "codex", session: "cx-1" })
  onRequest(ask, c)
  minutes(1)
  failed(c) // 按了 Esc：回复没传完，在网关看来是一次失败
  seconds(1)
  // 默认没订阅「已中断」，不发通知，但中枢记下了这次中断
  expect(emit(hook("run_interrupted", cx), both).reason).toBe("event off")
  await wait(61_000)
  expect(sent).toHaveLength(0)
  // 之后一次真的失败照发
  minutes(5)
  const d = gctx({ agent: "codex", session: "cx-1" })
  onRequest(ask, d)
  minutes(1)
  failed(d)
  await wait(61_000)
  expect(sent).toHaveLength(2)
  expect(sent[0].m.title).toBe("Codex 失败 · demo")
})

test("宿主重启后中枢不记得谁有 hook：同一会话的完成，网关发过了，随后 hook 报的不再发", async () => {
  const c = gctx({ agent: "claude-desktop" })
  onRequest(ask, c)
  minutes(2)
  onResponse(answer, c)
  seconds(1)
  expect(emit(hook("run_completed", { session: "sess-1", text: "ok" }), both)).toEqual({ sent: false, reason: "duplicate" })
  await settled()
  expect(sent).toHaveLength(2)
  expect(sent[0].m.title).toBe("Claude Desktop 完成 · demo")
  // 下一个回合：这个会话已经有 hook 上报，网关让给它
  minutes(1)
  const d = gctx({ agent: "claude-desktop" })
  onRequest(ask, d)
  minutes(1)
  onResponse(answer, d)
  expect(emit(hook("run_completed", { session: "sess-1", text: "again" }), both).sent).toBe(true)
  await settled()
  expect(sent).toHaveLength(4)
  expect(sent[2].m.title).toBe("Claude Code 完成 · demo")
})

test("没发出去的事件带原因记进日志；回合开始不记，被忽略的来源每种只记一次，正文和目录不进日志", async () => {
  const dir = mkdtempSync(join(tmpdir(), "agent-notify-log-"))
  const file = join(dir, "magpie-plugin.log")
  try {
    resetHub(file)
    const c = gctx()
    emit(hook("turn_started", { origin: sameSideOrigin(c.cwd) }), both)
    emit(hook("tool_failed", { text: "secret output" }), both)
    onRequest(ask, c)
    minutes(1)
    onResponse(answer, c)
    onRequest(ask, gctx({ origin: "gateway-key", session: "far-1" }))
    onRequest(ask, gctx({ origin: "gateway-key", session: "far-2" }))
    await settled()
    const lines = readFileSync(file, "utf8").trim().split("\n")
    expect(lines).toHaveLength(3)
    expect(lines[0]).toMatch(/ hook agent=claude event=tool_failed skipped \(event off\)$/)
    expect(lines[1]).toMatch(/ gateway agent=claude event=run_completed skipped \(covered by hooks\)$/)
    expect(lines[2]).toMatch(/ gateway agent=claude origin=gateway-key ignored \(not this computer's own agent\)$/)
    expect(lines.join("\n")).not.toMatch(/secret|demo/)
  } finally {
    resetHub()
    rmSync(dir, { recursive: true, force: true })
  }
})

test("账号掉登录走同样的渠道与统一通知形状，冷却期内只发一次", async () => {
  const ev = { provider: "codex", providerName: "Codex", account: "me@example.com", state: "signed-out" }
  onSignIn(ev, { options: both })
  onSignIn(ev, { options: both })
  await settled()
  expect(sent).toHaveLength(2)
  expect(sent[0].m).toMatchObject({
    emoji: "⚠️",
    title: "Codex 账号 me@example.com 已登出",
    body: "请在 magpie 中重新登录。",
    kind: "account",
    source: "account",
    lang: "zh",
    agent: "",
    account: { provider: "Codex", account: "me@example.com", state: "signed-out", days: 0 },
  })
  onSignIn(ev, { options: { ...both, accounts: false } })
  await settled()
  expect(sent).toHaveLength(2)
})

// ---- 本地服务 ----
test("上报的事件逐字段校验", () => {
  expect(parseEvent({ v: 1, agent: "Claude", event: "run_completed", origin: "wsl:Ubuntu-24.04", text: "x".repeat(9000) })).toMatchObject({ source: "hook", agent: "claude", kind: "run_completed", origin: "wsl:Ubuntu-24.04" })
  expect(parseEvent({ v: 1, agent: "AGY", event: "run_completed" })).toMatchObject({ source: "hook", agent: "antigravity", kind: "run_completed" })
  expect(options({ agents: ["agy", "claude_code", "antigravity"] }).agents).toEqual(["antigravity", "claude"])
  expect(parseEvent({ v: 1, agent: "claude", event: "run_completed", text: "x".repeat(9000) }).text).toHaveLength(8000)
  expect(parseEvent({ v: 1, agent: "claude", event: "run_completed", origin: "<b>evil</b>" }).origin).toBe("")
  expect(parseEvent({ v: 2, agent: "claude", event: "run_completed" })).toBeNull()
  expect(parseEvent({ v: 1, agent: "claude", event: "rm -rf" })).toBeNull()
  expect(parseEvent({ v: 1, event: "run_completed" })).toBeNull()
  expect(parseEvent({ v: 1, event: "test" })).not.toBeNull()
  expect(parseEvent([])).toBeNull()
})

test("事件 schema 与 Go↔插件 v1 共享契约夹具严格对齐", () => {
  // 模块内自洽性：页面选项集、默认集与可订阅集均由 events-schema.js 唯一驱动
  expect(EVENTS).toEqual([...eventSchemaModule.EVENTS])
  expect(WIRE_KINDS).toEqual([...eventSchemaModule.WIRE_EVENT_KINDS])
  expect(new Set(eventSchemaModule.EVENT_PAGE_ITEMS.map((e) => e.id))).toEqual(new Set(EVENTS))
  expect(eventSchemaModule.EVENT_EMOJI.account).toBe(eventSchemaModule.SPECIAL_EVENTS.account.emoji)

  const contractUrl = new URL("../../contracts/magpie-event-v1.json", import.meta.url)
  if (!existsSync(contractUrl)) return
  const fixture = JSON.parse(readFileSync(contractUrl, "utf8"))
  expect(PROTOCOL_VERSION).toBe(fixture.protocolVersion)
  expect([...EVENTS]).toEqual(fixture.subscribableEvents)
  expect([...eventSchemaModule.DEFAULT_EVENTS]).toEqual(fixture.defaultSelectedEvents)
  expect([...WIRE_KINDS]).toEqual(fixture.wireEvents)
  expect([...eventSchemaModule.TIMED_EVENTS]).toEqual(fixture.timedEvents)
  expect([...eventSchemaModule.TURN_END_EVENTS]).toEqual(fixture.turnEndEvents)
  expect([...HOOK_REPORTS_FAILURE]).toEqual(fixture.hookReportsFailureAgents)

  for (const tc of fixture.validCases) {
    expect("at" in tc.wire).toBe(false)
    expect(parseEvent(tc.wire)).toEqual(tc.expectedParsed)
  }
  for (const tc of fixture.invalidCases) {
    expect(parseEvent(tc.wire)).toBeNull()
  }
})

test("服务只认带口令的本机 JSON 请求，并把端口和口令写进端点文件", async () => {
  const home = mkdtempSync(join(tmpdir(), "agent-notify-"))
  const svc = await startService({ port: 0, home, getOptions: () => both })
  try {
    const endpoint = JSON.parse(readFileSync(join(home, ".agent-notify", "magpie-endpoint.json"), "utf8"))
    expect(endpoint.port).toBe(svc.port)
    expect(endpoint.token).toMatch(/^[0-9a-f]{64}$/)
    const url = `http://127.0.0.1:${svc.port}/event`
    const post = (headers, body) => fetch(url, { method: "POST", headers, body: typeof body === "string" ? body : JSON.stringify(body) })
    const ok = { "content-type": "application/json", [TOKEN_HEADER]: endpoint.token }
    const event = { v: 1, agent: "codex", event: "permission_required", cwd: "/w/demo", origin: "wsl:Ubuntu-24.04", tool: "shell" }

    expect((await post({ "content-type": "application/json" }, event)).status).toBe(401)
    expect((await post({ ...ok, [TOKEN_HEADER]: "0".repeat(64) }, event)).status).toBe(401)
    expect((await post({ ...ok, "content-type": "text/plain" }, event)).status).toBe(415)
    expect((await post(ok, "{not json")).status).toBe(400)
    expect((await post(ok, { v: 1, agent: "codex", event: "nope" })).status).toBe(400)
    // DNS 重绑定：请求打到本服务，Host 却是别的名字
    const rebound = await new Promise((resolve, reject) => {
      const req = httpRequest({ host: "127.0.0.1", port: svc.port, path: "/event", method: "POST", headers: { ...ok, host: "evil.example" } }, (res) => { res.resume(); resolve(res.statusCode) })
      req.on("error", reject)
      req.end(JSON.stringify(event))
    })
    expect(rebound).toBe(403)
    expect((await fetch(`http://127.0.0.1:${svc.port}/health`)).status).toBe(200)
    expect(sent).toHaveLength(0)

    const res = await post(ok, event)
    expect(res.status).toBe(202)
    expect(await res.json()).toEqual({ ok: true, sent: true })
    await settled()
    expect(sent).toHaveLength(2)
    expect(sent[0].m.title).toBe("Codex 等待授权 · demo")

    // 原子落盘不留临时文件；关闭后保留端点文件并复用口令，已安装的 hook 不用重配
    expect(readdirSync(join(home, ".agent-notify"))).toEqual(["magpie-endpoint.json"])
    await svc.close()
    expect(existsSync(join(home, ".agent-notify", "magpie-endpoint.json"))).toBe(true)
    const again = await startService({ port: 0, home, getOptions: () => both })
    expect(again.token).toBe(endpoint.token)
    await again.close()
  } finally {
    await svc.close().catch(() => {})
    rmSync(home, { recursive: true, force: true })
  }
})

test("probeHealth 区分本插件、非插件服务与关闭端口；过期 signal 不写端点文件", async () => {
  const home = mkdtempSync(join(tmpdir(), "agent-notify-probe-"))
  const svc = await startService({ port: 0, home, getOptions: () => both })
  const foreign = createServer((_req, res) => { res.writeHead(200); res.end("ok") })
  await new Promise((resolve) => foreign.listen(0, "127.0.0.1", resolve))
  const foreignPort = foreign.address().port
  try {
    expect(await probeHealth(svc.port)).toBe(true)
    expect(await probeHealth(foreignPort)).toBe(false)
    const closedPort = svc.port
    await svc.close()
    expect(await probeHealth(closedPort)).toBe(false)
    expect(await probeHealth(0)).toBe(false)

    // 预取消的 signal 直接放弃绑定且不写端点文件
    const abortedHome = mkdtempSync(join(tmpdir(), "agent-notify-abort-"))
    try {
      const ac = new AbortController()
      ac.abort()
      expect(await startService({ port: 0, home: abortedHome, signal: ac.signal })).toBeNull()
      expect(existsSync(join(abortedHome, ".agent-notify", "magpie-endpoint.json"))).toBe(false)
    } finally {
      rmSync(abortedHome, { recursive: true, force: true })
    }
  } finally {
    await svc.close().catch(() => {})
    await new Promise((resolve) => foreign.close(() => resolve()))
    rmSync(home, { recursive: true, force: true })
  }
})

test("host-options 从 plugins.json 读选项：精准匹配包名/路径、同毫秒 size 变更失效、实例隔离", async () => {
  const dir = mkdtempSync(join(tmpdir(), "agent-notify-magpie-"))
  const dir2 = mkdtempSync(join(tmpdir(), "agent-notify-magpie2-"))
  const file = join(dir, "plugins.json")
  const file2 = join(dir2, "plugins.json")
  const write = (plugins, at, target = file) => { writeFileSync(target, JSON.stringify({ plugins })); utimesSync(target, at, at) }
  try {
    expect(await storedOptions(dir, "/opt/plugins/agent-notify/magpie-plugin/")).toBeUndefined()
    write([{ spec: "@guotree/magpie-websearch@latest", options: { a: 1 } }, { spec: "/opt/plugins/agent-notify/magpie-plugin", options: { lang: "en" } }], 1000)
    expect(await storedOptions(dir, "/opt/plugins/agent-notify/magpie-plugin/")).toEqual({ lang: "en" })
    // 同一时间戳（同毫秒）但内容字节长度变了：size 变化必须让缓存失效
    write([{ spec: "/opt/plugins/agent-notify/magpie-plugin", options: { lang: "zh", minSeconds: 12 } }], 1000)
    expect(await storedOptions(dir, "/opt/plugins/agent-notify/magpie-plugin/")).toEqual({ lang: "zh", minSeconds: 12 })
    // Windows 上原位加载 WSL 里的目录：UNC 路径，大小写和斜杠方向都可能不同
    write([{ spec: "\\\\wsl.localhost\\Ubuntu-24.04\\home\\me\\agent-notify\\magpie-plugin", options: { minSeconds: 5 } }], 3000)
    expect(await storedOptions(dir, "//WSL.localhost/Ubuntu-24.04/home/me/agent-notify/magpie-plugin/")).toEqual({ minSeconds: 5 })
    // npm 包名匹配：精确等于或带 @ 版本号，拒绝同前缀其他包
    write([{ spec: "agent-notify-magpie-other@latest", options: { port: 9999 } }], 4000)
    expect(await storedOptions(dir, "/somewhere/else")).toBeUndefined()
    write([{ spec: "agent-notify-magpie", options: { port: 4001 } }], 4100)
    expect(await storedOptions(dir, "/somewhere/else")).toEqual({ port: 4001 })
    write([{ spec: "agent-notify-magpie@latest", options: { port: 4000 } }], 4200)
    expect(await storedOptions(dir, "/somewhere/else")).toEqual({ port: 4000 })
    // GitHub 仓库 spec 匹配（github:owner/repo、带分支/tag、https/git+https URL），拒绝同前缀其他仓库
    write([{ spec: "github:flashzzw/agent-notify-other", options: { port: 9999 } }], 4300)
    expect(await storedOptions(dir, "/somewhere/else")).toBeUndefined()
    write([{ spec: "github:flashzzw/agent-notify", options: { port: 4002 } }], 4400)
    expect(await storedOptions(dir, "/somewhere/else")).toEqual({ port: 4002 })
    write([{ spec: "github:FlashZZW/agent-notify#main", options: { port: 4003 } }], 4500)
    expect(await storedOptions(dir, "/somewhere/else")).toEqual({ port: 4003 })
    write([{ spec: "https://github.com/flashzzw/agent-notify.git#v0.1.0", options: { port: 4004 } }], 4600)
    expect(await storedOptions(dir, "/somewhere/else")).toEqual({ port: 4004 })
    // 按仓库根目录本地加载时，self 位于 magpie-plugin/ 子目录，仍需匹配仓库根路径
    write([{ spec: "/opt/plugins/agent-notify", options: { lang: "en", minSeconds: 3 } }], 4700)
    expect(await storedOptions(dir, "/opt/plugins/agent-notify/magpie-plugin/")).toEqual({ lang: "en", minSeconds: 3 })
    // 没设过选项，或列表里没有本插件
    write([{ spec: "agent-notify-magpie@latest" }, { spec: "other", options: { x: 1 } }], 5000)
    expect(await storedOptions(dir, "/somewhere/else")).toBeUndefined()

    // 独立实例缓存隔离 + 文件损坏后重建能立刻读到新值
    const storeA = createHostOptions({ dir, self: "/a" })
    const storeB = createHostOptions({ dir: dir2, self: "/b" })
    write([{ spec: "/a", options: { lang: "en" } }], 6000, file)
    write([{ spec: "/b", options: { lang: "zh" } }], 6000, file2)
    expect(await storeA.read()).toEqual({ lang: "en" })
    expect(await storeB.read()).toEqual({ lang: "zh" })
    writeFileSync(file, "{bad json")
    expect(await storeA.read()).toBeUndefined()
    write([{ spec: "/a", options: { lang: "zh" } }], 6000, file)
    expect(await storeA.read()).toEqual({ lang: "zh" })
  } finally {
    rmSync(dir, { recursive: true, force: true })
    rmSync(dir2, { recursive: true, force: true })
  }
})

// ---- 生命周期状态机：纯假 seam 验证零阻塞启动、后台接管、端口切换与停止 ----
function createFakeLifecycleTimers() {
  const scheduled = []
  return {
    scheduled,
    timers: {
      later(fn, ms) {
        const entry = { fn, ms, cancelled: false }
        scheduled.push(entry)
        return entry
      },
      cancel(entry) {
        if (entry) entry.cancelled = true
      },
    },
    active() {
      return scheduled.filter((t) => !t.cancelled)
    },
    async fireNext() {
      const next = scheduled.find((t) => !t.cancelled)
      if (!next) throw new Error("no active timer")
      next.cancelled = true
      await next.fn()
      // 等定时器里的异步微任务链落完
      for (let i = 0; i < 6; i++) await Promise.resolve()
      return next.ms
    },
  }
}

const flushMicrotasks = async (n = 8) => { for (let i = 0; i < n; i++) await Promise.resolve() }
const eaddrinuse = () => Object.assign(new Error("address in use"), { code: "EADDRINUSE" })

test("lifecycle：端口空闲时一次绑定就绪，同端口重入只更新最新选项不重复绑定", async () => {
  const logs = []
  let starts = 0
  let capturedGetOptions = null
  let stored = undefined
  const closed = []
  const ft = createFakeLifecycleTimers()
  const lc = createLifecycle({
    start: async ({ port, getOptions }) => {
      starts++
      capturedGetOptions = getOptions
      return { port, close: async () => { closed.push(port) } }
    },
    probe: async () => false,
    readOptions: async () => stored,
    timers: ft.timers,
    log: (line) => logs.push(line),
  })

  const s1 = await lc.ensure({ port: 3497, lang: "zh" })
  expect(s1.port).toBe(3497)
  expect(lc.status()).toEqual({ state: "listening", port: 3497, listening: true })
  expect(starts).toBe(1)
  expect(logs).toEqual(["service listening port=3497"])

  // 同端口重入不重新绑定，但最新选项生效；若 readOptions 有值则优先用 readOptions
  const s2 = await lc.ensure({ port: 3497, lang: "en" })
  expect(s2).toBe(s1)
  expect(starts).toBe(1)
  expect(await capturedGetOptions()).toEqual({ port: 3497, lang: "en" })
  stored = { port: 3497, lang: "zh", minSeconds: 9 }
  expect(await capturedGetOptions()).toEqual(stored)

  await lc.stop()
  expect(closed).toEqual([3497])
  expect(lc.status()).toEqual({ state: "idle", port: null, listening: false })
})

test("lifecycle：旧宿主占端口（peer）时 ensure 零等待返回，后台每 3s 探测并在让出后立刻接管", async () => {
  const logs = []
  const ft = createFakeLifecycleTimers()
  let peerAlive = true
  let startCalls = 0
  let probeCalls = 0
  let releaseFirstProbe
  const firstProbeGate = new Promise((r) => { releaseFirstProbe = r })

  const lc = createLifecycle({
    start: async ({ port }) => {
      startCalls++
      if (peerAlive) throw eaddrinuse()
      return { port, close: async () => {} }
    },
    probe: async () => {
      probeCalls++
      if (probeCalls === 1) await firstProbeGate
      return peerAlive
    },
    readOptions: async () => undefined,
    timers: ft.timers,
    log: (line) => logs.push(line),
  })

  // ensure 绝不等待 probe 或退避，哪怕 probe 还没返回也已立刻完成
  expect(await lc.ensure({ port: 3497 })).toBeNull()
  expect(lc.status()).toEqual({ state: "takeover", port: 3497, listening: false })
  expect(startCalls).toBe(1)

  // 同端口再次调用不会重复起定时器或重新绑定
  expect(await lc.ensure({ port: 3497 })).toBeNull()
  expect(startCalls).toBe(1)

  releaseFirstProbe()
  await flushMicrotasks()
  expect(logs).toEqual(["service takeover port=3497 holder=peer"])
  expect(ft.active().map((t) => t.ms)).toEqual([PEER_POLL_MS])

  // 旧宿主仍在服务：周期只探测 /health，不空建监听，也不重复刷日志
  expect(await ft.fireNext()).toBe(PEER_POLL_MS)
  expect(startCalls).toBe(1)
  expect(probeCalls).toBe(2)
  expect(logs).toEqual(["service takeover port=3497 holder=peer"])

  // 旧宿主让出端口：探测为 false 后立刻绑定接手
  peerAlive = false
  expect(await ft.fireNext()).toBe(PEER_POLL_MS)
  expect(startCalls).toBe(2)
  expect(lc.status()).toEqual({ state: "listening", port: 3497, listening: true })
  expect(ft.active()).toHaveLength(0)
  expect(logs).toEqual([
    "service takeover port=3497 holder=peer",
    "service listening port=3497",
  ])
})

test("lifecycle：外部占用（foreign）走指数退避封顶且不刷屏，转为 peer 时切回 3s 探测", async () => {
  const logs = []
  const ft = createFakeLifecycleTimers()
  let holder = "foreign" // "foreign" | "peer" | "free"

  const lc = createLifecycle({
    start: async ({ port }) => {
      if (holder !== "free") throw eaddrinuse()
      return { port, close: async () => {} }
    },
    probe: async () => holder === "peer",
    readOptions: async () => undefined,
    timers: ft.timers,
    log: (line) => logs.push(line),
  })

  await lc.ensure({ port: 3497 })
  await flushMicrotasks()
  expect(logs).toEqual(["service takeover port=3497 holder=foreign"])

  const observedDelays = []
  for (let i = 0; i < FOREIGN_BACKOFF_MS.length + 1; i++) {
    observedDelays.push(await ft.fireNext())
  }
  expect(observedDelays).toEqual([...FOREIGN_BACKOFF_MS, FOREIGN_BACKOFF_MS[FOREIGN_BACKOFF_MS.length - 1]])
  expect(logs).toEqual(["service takeover port=3497 holder=foreign"]) // 连续失败零刷屏

  // 占用者切换为另一个本插件实例：日志记录状态跃迁，切回 3s peer 探测
  holder = "peer"
  await ft.fireNext()
  expect(logs).toEqual([
    "service takeover port=3497 holder=foreign",
    "service takeover port=3497 holder=peer",
  ])
  expect(ft.active().map((t) => t.ms)).toEqual([PEER_POLL_MS])

  // 端口释放后成功接管
  holder = "free"
  await ft.fireNext()
  expect(lc.status()).toEqual({ state: "listening", port: 3497, listening: true })
})

test("lifecycle：端口切换与连续切换立即代际取消，不等待旧重试且不产生双监听", async () => {
  const logs = []
  const ft = createFakeLifecycleTimers()
  const signals = new Map()
  const closed = []
  let resolveSlow3498

  const lc = createLifecycle({
    start: async ({ port, signal }) => {
      signals.set(port, signal)
      if (port === 3497) throw eaddrinuse()
      if (port === 3498) {
        await new Promise((r) => { resolveSlow3498 = r })
        return { port: 3498, close: async () => { closed.push(3498) } }
      }
      return { port, close: async () => { closed.push(port) } }
    },
    probe: async () => true,
    readOptions: async () => undefined,
    timers: ft.timers,
    log: (line) => logs.push(line),
  })

  // 3497 进入接管并挂起 3s 定时器
  await lc.ensure({ port: 3497 })
  await flushMicrotasks()
  expect(ft.active()).toHaveLength(1)

  // 切到 3498（挂在慢启动中），旧 3497 定时器和 signal 立即取消
  const p3498 = lc.ensure({ port: 3498 })
  expect(signals.get(3497).aborted).toBe(true)
  expect(ft.active()).toHaveLength(0)

  // 3498 还没完成时再切到 3499：3499 立刻就绪，不卡在 3498
  const s3499 = await lc.ensure({ port: 3499 })
  expect(signals.get(3498).aborted).toBe(true)
  expect(s3499.port).toBe(3499)
  expect(lc.status()).toEqual({ state: "listening", port: 3499, listening: true })

  // 晚到的 3498 解析出来后必须被立即关闭，绝不覆盖 3499
  resolveSlow3498()
  expect(await p3498).toBeNull()
  expect(closed).toEqual([3498])
  expect(lc.status()).toEqual({ state: "listening", port: 3499, listening: true })
  expect(logs).toEqual([
    "service takeover port=3497 holder=peer",
    "service switch from=3497 to=3498",
    "service switch from=3498 to=3499",
    "service listening port=3499",
  ])
})

test("lifecycle：非 EADDRINUSE 绑定错误不空转，回绑同端口先等旧关闭完成", async () => {
  const logs = []
  const ft = createFakeLifecycleTimers()
  const events = []
  let failFatal = true
  const releaseClose = new Map()

  const lc = createLifecycle({
    start: async ({ port }) => {
      events.push(`start:${port}`)
      if (failFatal) throw Object.assign(new Error("permission denied"), { code: "EACCES" })
      return {
        port,
        close: () => new Promise((r) => {
          events.push(`closing:${port}`)
          releaseClose.set(port, () => { events.push(`closed:${port}`); r() })
        }),
      }
    },
    probe: async () => false,
    readOptions: async () => undefined,
    timers: ft.timers,
    log: (line) => logs.push(line),
  })

  expect(await lc.ensure({ port: 80 })).toBeNull()
  expect(lc.status()).toEqual({ state: "idle", port: 80, listening: false })
  expect(ft.active()).toHaveLength(0)
  expect(logs).toEqual(["service error port=80 code=EACCES"])

  // 下一次调用恢复正常
  failFatal = false
  expect((await lc.ensure({ port: 3497 })).port).toBe(3497)
  // 切到 3498（不等 3497 的 close），再立刻切回 3497：回绑 3497 时必须等上一次 3497 的 close 完成
  await lc.ensure({ port: 3498 })
  const back3497 = lc.ensure({ port: 3497 })
  await flushMicrotasks()
  expect(events).toEqual(["start:80", "start:3497", "closing:3497", "start:3498", "closing:3498"])

  // 释放 3497 的关闭后，3497 立刻重新绑定（即使 3498 还没关完也不阻塞）
  releaseClose.get(3497)()
  expect((await back3497).port).toBe(3497)
  expect(events).toEqual(["start:80", "start:3497", "closing:3497", "start:3498", "closing:3498", "closed:3497", "start:3497"])

  // stop() 会等待所有在途关闭全部落完
  const stopping = lc.stop()
  await flushMicrotasks()
  releaseClose.get(3498)()
  releaseClose.get(3497)()
  await stopping
  expect(lc.status()).toEqual({ state: "idle", port: null, listening: false })
})

test("宿主入口 index.mjs 仅导出 default，端口被占时 server() 立即返回不阻塞", async () => {
  expect(Object.keys(pluginEntry)).toEqual(["default"])
  expect(pluginEntry.default.id).toBe("agent-notify")
  expect(typeof pluginEntry.default.server).toBe("function")

  const blocker = createServer((_req, res) => { res.writeHead(200); res.end("busy") })
  await new Promise((resolve) => blocker.listen(0, "127.0.0.1", resolve))
  const busyPort = blocker.address().port
  try {
    const t0 = Date.now()
    const res = await pluginEntry.default.server({}, { port: busyPort })
    const elapsed = Date.now() - t0
    expect(res).toEqual({})
    expect(elapsed).toBeLessThan(1500)
  } finally {
    await stopService()
    await new Promise((resolve) => blocker.close(() => resolve()))
  }
})

// ---- 最小 DOM 桩：直接执行真实 page/channels-schema.js 与 page/app.js 验证页面行为 ----
function makeNode(tag) {
  const listeners = new Map()
  const attrs = new Map()
  const node = {
    tagName: tag.toUpperCase(),
    className: "",
    id: "",
    type: "",
    value: "",
    placeholder: "",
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
  return node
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
  const schemaSrc = readFileSync(new URL("../page/channels-schema.js", import.meta.url), "utf8")
  const eventSchemaSrc = readFileSync(new URL("../page/events-schema.js", import.meta.url), "utf8")
  const agentSchemaSrc = readFileSync(new URL("../page/agents-schema.js", import.meta.url), "utf8")
  const appSrc = readFileSync(new URL("../page/app.js", import.meta.url), "utf8")
  vm.runInContext(schemaSrc, ctx, { filename: "channels-schema.js" })
  vm.runInContext(eventSchemaSrc, ctx, { filename: "events-schema.js" })
  vm.runInContext(agentSchemaSrc, ctx, { filename: "agents-schema.js" })
  vm.runInContext(appSrc, ctx, { filename: "app.js" })
  await new Promise((r) => setTimeout(r, 0))
  return { root, document, savedCalls, setTheme: (th) => themeHandler?.(th) }
}

test("配置页随包发布，无内联脚本、无网络调用，且共享 schema 与打包清单完整", () => {
  const pkg = JSON.parse(readFileSync(new URL("../package.json", import.meta.url), "utf8"))
  expect(pkg.magpie.page.file).toBe("page/index.html")
  expect(pkg.magpie.permissions).toEqual([])
  for (const pattern of ["toast.ps1", "page/*.html", "page/*.js", "page/*.css", "page/package.json", "icons/*.png"]) expect(pkg.files).toContain(pattern)
  const html = readFileSync(new URL("../page/index.html", import.meta.url), "utf8")
  expect(html).toContain('<script src="_magpie/bridge.js"></script>')
  expect(html).toContain('<script src="channels-schema.js"></script>')
  expect(html).toContain('<script src="events-schema.js"></script>')
  expect(html).toContain('<script src="agents-schema.js"></script>')
  expect(html).toContain('<script src="app.js"></script>')
  expect(html).not.toMatch(/<script(?![^>]*\ssrc=)[^>]*>/)
  expect(html).not.toMatch(/\son[a-z]+=/i)
  for (const file of ["../page/channels-schema.js", "../page/events-schema.js", "../page/agents-schema.js", "../page/app.js"]) {
    const js = readFileSync(new URL(file, import.meta.url), "utf8")
    expect(js).not.toMatch(/\bfetch\(|XMLHttpRequest|WebSocket|EventSource|sendBeacon|innerHTML|\beval\(/)
  }
})

test("配置页由 schema 驱动：关闭折叠/开启展开、实时校验告警、透传未知字段与语言切换", async () => {
  const { root, document, savedCalls, setTheme } = await mountPage({
    port: 4123,
    cooldownSeconds: 45,
    channels: {
      wecom: { enabled: false, webhook: "" },
      legacyCustom: { enabled: true, url: "https://keep.me" },
    },
  })

  const card = (id) => root.findAll((n) => n.getAttribute("data-channel") === id)[0]
  const switchOf = (node) => node.findAll((n) => n.getAttribute("role") === "switch")[0]
  const bodyOf = (node) => node.findAll((n) => n.className === "chan-body")[0]
  const inputOf = (id) => root.findAll((n) => n.id === id)[0]
  const hintOf = (node) => node.findAll((n) => n.className === "hint")[0]
  const saveBtn = () => root.findAll((n) => n.tagName === "BUTTON" && n.className === "primary")[0]

  // 初始：toast 开、urgent 关；wecom 关且字段折叠；保存按钮禁用
  expect(switchOf(card("toast")).getAttribute("aria-checked")).toBe("true")
  expect(inputOf("ch-toast-urgent").getAttribute("aria-checked")).toBe("false")
  expect(switchOf(card("wecom")).getAttribute("aria-checked")).toBe("false")
  expect(bodyOf(card("wecom")).hidden).toBe(true)
  expect(saveBtn().disabled).toBe(true)

  // 开启 toast.urgent 开关
  inputOf("ch-toast-urgent").dispatch("click")
  expect(inputOf("ch-toast-urgent").getAttribute("aria-checked")).toBe("true")
  expect(saveBtn().disabled).toBe(false)

  // 打开 wecom：立即展开密码框，提示需填地址（非红字错误），保存按钮可用
  switchOf(card("wecom")).dispatch("click")
  expect(bodyOf(card("wecom")).hidden).toBe(false)
  expect(inputOf("ch-wecom-webhook").type).toBe("password")
  expect(hintOf(card("wecom")).hidden).toBe(false)
  expect(hintOf(card("wecom")).children[0].className).toBe("")
  expect(saveBtn().disabled).toBe(false)

  // 输入非法地址：出现红字 warn 提示
  const inp = inputOf("ch-wecom-webhook")
  inp.value = "https://example.com/bad"
  inp.dispatch("input")
  expect(hintOf(card("wecom")).hidden).toBe(false)
  expect(hintOf(card("wecom")).children[0].className).toBe("warn")
  expect(hintOf(card("wecom")).textContent).toContain("企业微信")

  // 输入合法企微地址：告警消失
  inp.value = "  https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=ok123  "
  inp.dispatch("input")
  expect(hintOf(card("wecom")).hidden).toBe(true)

  // 保存时整份写回，未知顶层字段与未知渠道原样保留
  saveBtn().dispatch("click")
  await new Promise((r) => setTimeout(r, 0))
  expect(savedCalls).toHaveLength(1)
  expect(savedCalls[0]).toMatchObject({
    port: 4123,
    cooldownSeconds: 45,
    channels: {
      toast: { enabled: true, urgent: true },
      wecom: { enabled: true, webhook: "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=ok123" },
      legacyCustom: { enabled: true, url: "https://keep.me" },
    },
  })

  // 关闭 wecom：字段折叠，但已填地址不清空
  switchOf(card("wecom")).dispatch("click")
  expect(bodyOf(card("wecom")).hidden).toBe(true)
  switchOf(card("wecom")).dispatch("click")
  expect(bodyOf(card("wecom")).hidden).toBe(false)
  expect(inputOf("ch-wecom-webhook").value).toBe("https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=ok123")

  // 切换界面语言到英文：渠道标题按 schema 切英文；总开关即时保存且不夹带未保存改动
  setTheme({ lang: "en-US" })
  expect(document.documentElement.lang).toBe("en")
  expect(card("wecom").textContent).toContain("WeCom group robot")
  const masterSwitch = root.findAll((n) => n.tagName === "HEADER")[0].findAll((n) => n.getAttribute("role") === "switch")[0]
  masterSwitch.dispatch("click")
  await new Promise((r) => setTimeout(r, 0))
  expect(savedCalls).toHaveLength(2)
  expect(savedCalls[1].enabled).toBe(false)
})

test("插件图标是随包发布的 Material Icons 铃铛：页签和插件列表用同一份，不联网", () => {
  const pkg = JSON.parse(readFileSync(new URL("../package.json", import.meta.url), "utf8"))
  // 页签图标：magpie 要求它和页面文件在同一个目录里
  expect(pkg.magpie.page.icon).toBe("page/icon.svg")
  expect(pkg.files).toContain("page/*.svg")
  const svg = readFileSync(new URL("../page/icon.svg", import.meta.url))
  // 与 google/material-design-icons 的 src/social/notifications/materialicons/24px.svg 逐字节相同
  expect(createHash("sha256").update(svg).digest("hex")).toBe("c43e401f607f9c98627a7c3d6fa5c5a959498adfd419c6d6272c15c559b6965d")
  expect(svg.toString("utf8")).not.toMatch(/<script|\son[a-z]+=|href=|url\(|<image|<foreignObject/i)
  // 插件列表里的图标：内嵌同一份图，不给 https 地址，magpie 不用去下载
  expect(pkg.magpie.icon).toBe(`data:image/svg+xml;base64,${svg.toString("base64")}`)
})

test("仓库根 package.json 与 magpie-plugin/package.json 保持一致以支持 GitHub 直接安装", () => {
  const sub = JSON.parse(readFileSync(new URL("../package.json", import.meta.url), "utf8"))
  const root = JSON.parse(readFileSync(new URL("../../package.json", import.meta.url), "utf8"))
  expect(root.name).toBe(sub.name)
  expect(root.version).toBe(sub.version)
  expect(root.type).toBe("module")
  expect(root.main).toBe("./magpie-plugin/index.mjs")
  expect(root.files).toEqual(sub.files.map((f) => `magpie-plugin/${f}`))
  expect(root.magpie.hooks).toBe("./magpie-plugin/notify.hooks.mjs")
  expect(root.magpie.icon).toBe(sub.magpie.icon)
  expect(root.magpie.page).toEqual({
    ...sub.magpie.page,
    file: `magpie-plugin/${sub.magpie.page.file}`,
    icon: `magpie-plugin/${sub.magpie.page.icon}`,
  })
  expect(root.magpie.options).toEqual(sub.magpie.options)
  expect(root.magpie.permissions).toEqual(sub.magpie.permissions)
})
