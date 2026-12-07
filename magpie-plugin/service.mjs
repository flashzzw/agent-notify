// 本地服务：只监听 127.0.0.1，接收 Agent hook 上报的事件（agent-notify 的转发
// 模式），交给分发中枢。网关看不到「等待授权 / 等待输入」，这些只能由 hook 报上来。
// 本模块只管单次监听、请求校验、健康探测与端点文件写入，不含重试或全局单例状态。
//
// 防护：
// - 每个请求都要带口令（x-agent-notify-token）。口令随机生成，和端口一起写在
//   用户主目录下的端点文件里，只有本机用户读得到；网页拿不到它，也就发不了通知。
// - Host 只认本服务自己的地址，挡住 DNS 重绑定。
// - 请求体限长，字段逐个校验、截断。
import { createServer, request as httpRequest } from "node:http"
import { randomBytes, timingSafeEqual } from "node:crypto"
import { mkdir, readFile, rename, unlink, writeFile } from "node:fs/promises"
import { homedir } from "node:os"
import { dirname, join } from "node:path"
import eventSchemaModule from "./page/events-schema.js"
import agentSchemaModule from "./page/agents-schema.js"
import { emit } from "./hub.mjs"

const { normalizeAgentId } = agentSchemaModule

export const PROTOCOL_VERSION = 1
export const TOKEN_HEADER = "x-agent-notify-token"
export const HEALTH_HEADER = "x-agent-notify"
export const WIRE_KINDS = eventSchemaModule.WIRE_EVENT_KINDS
const BODY_LIMIT = 64 * 1024
const KINDS = new Set(WIRE_KINDS)
const ORIGIN = /^(?:windows|linux|wsl(?::[\w.\- ]{1,64})?)$/

export const endpointFile = (home = homedir()) => join(home, ".agent-notify", "magpie-endpoint.json")

async function loadToken(file) {
  try {
    const token = JSON.parse(await readFile(file, "utf8"))?.token
    if (typeof token === "string" && /^[0-9a-f]{64}$/.test(token)) return token
  } catch {}
  return randomBytes(32).toString("hex")
}

const str = (v, max) => typeof v === "string" ? v.slice(0, max) : ""

// 把上报的 JSON 变成中枢认识的事件；不合规返回 null
export function parseEvent(body) {
  if (body === null || typeof body !== "object" || Array.isArray(body)) return null
  if (body.v !== PROTOCOL_VERSION || !KINDS.has(body.event)) return null
  const agent = normalizeAgentId(str(body.agent, 40))
  if (!agent && body.event !== "test") return null
  const origin = str(body.origin, 80)
  return {
    source: "hook", agent, kind: body.event,
    session: str(body.session, 200), cwd: str(body.cwd, 1000),
    origin: ORIGIN.test(origin) ? origin : "",
    model: str(body.model, 200), tool: str(body.tool, 200), text: str(body.text, 8000),
  }
}

function reply(res, status, body) {
  const data = JSON.stringify(body)
  res.writeHead(status, { "content-type": "application/json; charset=utf-8", "cache-control": "no-store", [HEALTH_HEADER]: "1" })
  res.end(data)
}

function readBody(req) {
  return new Promise((resolve, reject) => {
    const chunks = []
    let size = 0
    req.on("data", (c) => {
      size += c.length
      if (size > BODY_LIMIT) { reject(new Error("too large")); req.destroy(); return }
      chunks.push(c)
    })
    req.on("end", () => resolve(Buffer.concat(chunks).toString("utf8")))
    req.on("error", reject)
  })
}

function closeServer(server) {
  return new Promise((resolve) => {
    try {
      server.close(() => resolve())
    } catch {
      resolve()
    }
  })
}

// 原子写入端点文件：先写同目录临时文件再 rename，避免 Go 转发端读到半写 JSON；
// Windows 偶遇文件锁时退回直接覆盖，任何落盘失败都不阻断服务运行。
async function writeEndpointAtomically(file, payload) {
  let tmp = ""
  try {
    await mkdir(dirname(file), { recursive: true })
    tmp = `${file}.${process.pid}.${randomBytes(4).toString("hex")}.tmp`
    await writeFile(tmp, payload, { mode: 0o600 })
    await rename(tmp, file)
    tmp = ""
  } catch (err) {
    if (tmp) await unlink(tmp).catch(() => {})
    if (err?.code === "EPERM" || err?.code === "EBUSY" || err?.code === "EACCES") {
      try { await writeFile(file, payload, { mode: 0o600 }) } catch {}
    }
  }
}

// 探测 127.0.0.1:<port>/health 是否由另一个 agent-notify 插件实例提供服务。
// 直连回环（绕过环境变量里的 HTTP_PROXY），任何超时或异常均返回 false。
export function probeHealth(port, { timeoutMs = 500 } = {}) {
  const p = Number(port)
  if (!Number.isInteger(p) || p < 1 || p > 65535) return Promise.resolve(false)
  return new Promise((resolve) => {
    let settled = false
    const finish = (ok) => {
      if (settled) return
      settled = true
      clearTimeout(timer)
      resolve(ok)
    }
    const req = httpRequest({
      host: "127.0.0.1",
      port: p,
      path: "/health",
      method: "GET",
      headers: { host: `127.0.0.1:${p}`, connection: "close" },
    }, (res) => {
      const ok = res.statusCode === 200 && res.headers[HEALTH_HEADER] === "1"
      res.resume()
      finish(ok)
    })
    const timer = setTimeout(() => {
      req.destroy()
      finish(false)
    }, timeoutMs)
    timer.unref?.()
    req.on("error", () => finish(false))
    req.end()
  })
}

// 启动单次服务。port 传 0 由系统挑一个（测试用）；getOptions 每次上报时取当前选项。
// 监听成功且 signal 未取消时才写端点文件：端口被占或代际已过期时绝不覆盖它。
// close() 保留端点文件不删，供重启/热替换宿主复用既有 64 位口令。
export async function startService({ port, home = homedir(), getOptions = () => undefined, signal } = {}) {
  if (signal?.aborted) return null
  const file = endpointFile(home)
  const token = await loadToken(file)
  if (signal?.aborted) return null
  const expected = Buffer.from(token)
  let bound = 0

  const server = createServer(async (req, res) => {
    try {
      const host = String(req.headers.host ?? "")
      if (host !== `127.0.0.1:${bound}` && host !== `localhost:${bound}`) return reply(res, 403, { ok: false, error: "bad host" })
      const path = new URL(req.url ?? "/", "http://127.0.0.1").pathname
      if (req.method === "GET" && path === "/health") return reply(res, 200, { ok: true, name: "agent-notify" })
      if (path !== "/event") return reply(res, 404, { ok: false, error: "not found" })
      if (req.method !== "POST") return reply(res, 405, { ok: false, error: "method not allowed" })
      const got = Buffer.from(String(req.headers[TOKEN_HEADER] ?? ""))
      if (got.length !== expected.length || !timingSafeEqual(got, expected)) return reply(res, 401, { ok: false, error: "bad token" })
      if (!String(req.headers["content-type"] ?? "").toLowerCase().startsWith("application/json")) return reply(res, 415, { ok: false, error: "json only" })
      let event
      try { event = parseEvent(JSON.parse(await readBody(req))) } catch { event = null }
      if (!event) return reply(res, 400, { ok: false, error: "bad event" })
      // 发送在后台进行，这里立即回答：hook 不能拖住 Agent
      reply(res, 202, { ok: true, ...emit(event, await getOptions()) })
    } catch {
      try { reply(res, 500, { ok: false, error: "internal" }) } catch {}
    }
  })

  await new Promise((resolve, reject) => {
    server.once("error", reject)
    server.listen(port, "127.0.0.1", () => { server.off("error", reject); resolve() })
  })
  bound = server.address().port
  server.unref?.()

  if (signal?.aborted) {
    await closeServer(server)
    return null
  }
  const payload = JSON.stringify({ port: bound, token, pid: process.pid, startedAt: new Date().toISOString() })
  await writeEndpointAtomically(file, payload)
  if (signal?.aborted) {
    await closeServer(server)
    return null
  }
  return { port: bound, token, file, close: () => closeServer(server) }
}
