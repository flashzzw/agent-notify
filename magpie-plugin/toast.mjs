// Windows Toast：通过 Windows PowerShell 调 WinRT 弹出。magpie 跑在 Windows 上时
// 直接调 powershell.exe；跑在 WSL 里时走互操作。请求整体以 Base64 经 stdin 传入，
// 固定脚本存于同目录 toast.ps1（与 Go 端 internal/notify/toast.ps1 共享契约），
// 用户文本只会进 XML 文本节点，不会变成可执行代码。
import { spawn } from "node:child_process"
import { createHash } from "node:crypto"
import { existsSync, readFileSync } from "node:fs"
import { cut, originLabel } from "./message.mjs"
import eventSchemaModule from "./page/events-schema.js"
import agentSchemaModule from "./page/agents-schema.js"

const { EVENT_TOAST_EXPIRATION, URGENT_EVENTS } = eventSchemaModule
const { TOAST_IDENTITIES, normalizeAgentId } = agentSchemaModule
const URGENT_SET = new Set(URGENT_EVENTS)

const WSL_POWERSHELL = "/mnt/c/Windows/System32/WindowsPowerShell/v1.0/powershell.exe"
const TIMEOUT = 10_000
const DEFAULT_DURATION = "long"
const DEFAULT_EXPIRATION_SECONDS = 300
const DEFAULT_AUDIO_SRC = "ms-winsoundevent:Notification.Default"

const SCRIPT = readFileSync(new URL("./toast.ps1", import.meta.url), "utf8")

const esc = (s) => String(s).replace(/[<>&"']/g, (c) => ({ "<": "&lt;", ">": "&gt;", "&": "&amp;", '"': "&quot;", "'": "&apos;" })[c])
// XML 1.0 不允许的控制字符与非字符会让整条通知 LoadXml 失败
const clean = (s) => String(s ?? "").replace(/[\u0000-\u0008\u000B\u000C\u000E-\u001F\uFFFE\uFFFF]/g, "")

const icons = new Map()
function identity(agent) {
  const id = TOAST_IDENTITIES[normalizeAgentId(agent)]
  const out = { AppID: `AgentNotify.Desktop${id?.suffix ?? ""}`, DisplayName: id?.name ?? "Agent Notify" }
  if (!id) return out
  if (!icons.has(id.icon)) {
    try {
      const bytes = readFileSync(new URL(`./icons/${id.icon}`, import.meta.url))
      icons.set(id.icon, { file: `${createHash("sha256").update(bytes).digest("hex")}.png`, data: bytes.toString("base64") })
    } catch { icons.set(id.icon, null) }
  }
  const icon = icons.get(id.icon)
  return icon ? { ...out, IconFile: icon.file, Icon: icon.data } : out
}

// 按事件语义细化过期时长（等待授权/等待输入/账号提醒 30 分钟，失败 15 分钟，完成 5 分钟，
// 中断/子代理/测试更短）；Win11 scenario="urgent" 默认关闭（opt-in），仅对高优阻塞/失败事件生效，
// Windows 10 上由 toast.ps1 按 OS Build 自动降级为标准通知。
export function policyForEvent(kind, { urgent = false } = {}) {
  const expirationSeconds = EVENT_TOAST_EXPIRATION[kind] ?? DEFAULT_EXPIRATION_SECONDS
  const scenario = urgent === true && URGENT_SET.has(kind) ? "urgent" : ""
  return {
    duration: DEFAULT_DURATION,
    scenario,
    expirationSeconds,
    audioSrc: DEFAULT_AUDIO_SRC,
  }
}

function normalizePolicy(kind, urgent, override) {
  const base = policyForEvent(kind, { urgent })
  if (!override || typeof override !== "object") return base
  const duration = typeof override.duration === "string" && override.duration.trim() ? override.duration.trim() : base.duration
  const scenario = typeof override.scenario === "string" && override.scenario.trim() ? override.scenario.trim() : base.scenario
  const expirationSeconds = Number.isInteger(override.expirationSeconds) && override.expirationSeconds > 0
    ? override.expirationSeconds
    : base.expirationSeconds
  const audioSrc = typeof override.audioSrc === "string" && override.audioSrc.trim() ? override.audioSrc.trim() : base.audioSrc
  return { duration, scenario, expirationSeconds, audioSrc }
}

// buildRequest 依据 Agent 身份、事件策略与归一化文本构造发往 toast.ps1 的结构化请求。
// 正文只有文字：Agent 图标只作为通知身份小图标显示在顶部来源名旁，不在正文前再放一张大图。
export function buildRequest({ agent, kind, title, body, attribution, urgent = false, policy } = {}) {
  const id = identity(agent)
  const p = normalizePolicy(kind, urgent, policy)
  const attr = cut(clean(attribution).trim(), 60)
  const scenarioAttr = p.scenario ? ` scenario="${esc(clean(p.scenario))}"` : ""
  let xml = `<toast duration="${esc(clean(p.duration))}"${scenarioAttr}><visual><binding template="ToastGeneric">`
  xml += `<text>${esc(cut(clean(title), 120))}</text><text>${esc(cut(clean(body), 1200))}</text>`
  if (attr) xml += `<text placement="attribution">${esc(attr)}</text>`
  xml += `</binding></visual><audio src="${esc(clean(p.audioSrc))}"/></toast>`
  return { ...id, XML: xml, ExpirationSeconds: p.expirationSeconds }
}

// m: build() 的结果。Toast 自带时间，插件端底部一行放项目和来源。
export function request(m, config = {}) {
  const origin = originLabel(m.origin)
  const attribution = [m.project, origin].filter(Boolean).join(" · ")
  return buildRequest({
    agent: m.agent,
    kind: m.kind,
    title: m.title,
    body: m.body,
    attribution,
    urgent: config?.urgent === true,
  })
}

export function powershell(platform = process.platform) {
  if (platform === "win32") return "powershell.exe"
  return existsSync(WSL_POWERSHELL) ? WSL_POWERSHELL : ""
}

const spawnRun = (file, args, input) => new Promise((resolve) => {
  let done = false
  const finish = (r) => { if (!done) { done = true; clearTimeout(timer); resolve(r) } }
  let child
  try {
    child = spawn(file, args, { stdio: ["pipe", "ignore", "ignore"], windowsHide: true })
  } catch (e) { resolve({ ok: false, error: `spawn: ${e?.code ?? "failed"}` }); return }
  const timer = setTimeout(() => { try { child.kill() } catch {} finish({ ok: false, error: "timeout" }) }, TIMEOUT)
  child.on("error", (e) => finish({ ok: false, error: `spawn: ${e?.code ?? "failed"}` }))
  // PowerShell 失败时可能把请求内容打出来，所以只报退出码
  child.on("close", (code) => finish(code === 0 ? { ok: true } : { ok: false, error: `powershell exit ${code}` }))
  child.stdin.on("error", () => {})
  child.stdin.end(input)
})
let run = spawnRun
// 测试用：换掉起进程的那一步；不传参数恢复
export const setRunner = (fn) => { run = fn ?? spawnRun }

export async function send(m, config = {}) {
  const file = powershell()
  if (!file) return { ok: false, error: "Windows PowerShell not found (Windows or WSL interop required)" }
  const input = Buffer.from(JSON.stringify(request(m, config)), "utf8").toString("base64")
  const encoded = Buffer.from(SCRIPT, "utf16le").toString("base64")
  return run(file, ["-NoLogo", "-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-EncodedCommand", encoded], input)
}
