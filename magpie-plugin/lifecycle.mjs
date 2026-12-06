// 本地服务的后台生命周期状态机。
//
// 职责：
// - 让宿主入口 server() 永远快速返回（最多做一次本机即时绑定，遇 EADDRINUSE 立刻把
//   接管转给后台 unref() 调度器，绝不阻塞 magpie 的 20s 插件加载超时）。
// - 端口被占时在后台区分「另一个 agent-notify 实例（旧宿主或终端短命 magpie 命令）」
//   与「外部程序」：前者每 3s 探测 /health 等它让出后立刻接手，后者按 3s→6s→15s→30s
//   封顶退避重试；两者均 unref()，不阻滞宿主进程退出。
// - 切换端口或 stop() 时递增代际（generation）、abort 在途启动、取消旧定时器并关闭旧监听，
//   保证零双监听、零旧尝试反写端点文件。
// - 状态跃迁时经由可选日志 seam 记录单行摘要（不含口令，周期轮询不刷屏）。
import { options } from "./options.mjs"
import { startService, probeHealth } from "./service.mjs"
import { createHostOptions } from "./host-options.mjs"
import { logLine } from "./hub.mjs"

export const PEER_POLL_MS = 3000
export const FOREIGN_BACKOFF_MS = [3000, 6000, 15000, 30000]

const defaultTimers = {
  later(fn, ms) {
    const t = setTimeout(fn, ms)
    t.unref?.()
    return t
  },
  cancel(t) {
    clearTimeout(t)
  },
}

const safeCode = (err) => String(err?.code || err?.name || "error").replace(/[^\w.\-]/g, "_").slice(0, 40)

export function createLifecycle({
  start = startService,
  probe = probeHealth,
  readOptions,
  timers = defaultTimers,
  log = logLine,
} = {}) {
  const hostStore = readOptions ? null : createHostOptions()
  const fetchStoredOptions = readOptions ?? (() => hostStore.read())

  let generation = 0
  let targetPort = null
  let state = "idle" // "idle" | "starting" | "listening" | "takeover"
  let server = null
  let controller = null
  let timer = null
  let initialPromise = null
  let latestOptions = undefined
  let reportedHolder = null // "peer" | "foreign" | null
  let foreignAttempt = 0
  const closingByPort = new Map() // port -> Promise<void>

  const safeLog = (line) => {
    try { log?.(line) } catch {}
  }

  async function getOptions() {
    try {
      const fresh = await fetchStoredOptions()
      if (fresh !== undefined) return fresh
    } catch {}
    return latestOptions
  }

  function clearTimer() {
    if (timer !== null) {
      timers.cancel(timer)
      timer = null
    }
  }

  function schedule(gen, ms, fn) {
    clearTimer()
    if (gen !== generation) return
    timer = timers.later(() => {
      timer = null
      if (gen !== generation) return
      void fn()
    }, ms)
  }

  function invokeClose(svc) {
    try {
      return Promise.resolve(svc?.close?.())
    } catch (err) {
      return Promise.reject(err)
    }
  }

  function detachServer() {
    if (!server) return Promise.resolve()
    const prev = server
    const prevPort = prev.port
    server = null
    const done = invokeClose(prev)
      .catch(() => {})
      .finally(() => {
        if (closingByPort.get(prevPort) === done) closingByPort.delete(prevPort)
      })
    closingByPort.set(prevPort, done)
    return done
  }

  async function safeClose(svc) {
    try { await svc?.close?.() } catch {}
  }

  async function enterTakeover(gen, port, signal) {
    let peer = false
    try { peer = Boolean(await probe(port)) } catch { peer = false }
    if (gen !== generation || signal.aborted) return
    const holder = peer ? "peer" : "foreign"
    if (reportedHolder !== holder) {
      reportedHolder = holder
      safeLog(`service takeover port=${port} holder=${holder}`)
    }
    if (peer) {
      foreignAttempt = 0
      schedule(gen, PEER_POLL_MS, () => peerTick(gen, port, signal))
    } else {
      const delay = FOREIGN_BACKOFF_MS[Math.min(foreignAttempt, FOREIGN_BACKOFF_MS.length - 1)]
      foreignAttempt++
      schedule(gen, delay, () => bindOnce(gen, port, signal, { awaitTakeover: true }))
    }
  }

  async function peerTick(gen, port, signal) {
    if (gen !== generation || signal.aborted) return
    let peer = false
    try { peer = Boolean(await probe(port)) } catch { peer = false }
    if (gen !== generation || signal.aborted) return
    if (peer) {
      schedule(gen, PEER_POLL_MS, () => peerTick(gen, port, signal))
      return
    }
    await bindOnce(gen, port, signal, { awaitTakeover: true })
  }

  async function bindOnce(gen, port, signal, { awaitTakeover }) {
    if (gen !== generation || signal.aborted) return null
    try {
      const svc = await start({ port, getOptions, signal })
      if (gen !== generation || signal.aborted) {
        await safeClose(svc)
        return null
      }
      if (!svc) {
        state = "idle"
        return null
      }
      server = svc
      state = "listening"
      reportedHolder = null
      foreignAttempt = 0
      safeLog(`service listening port=${svc.port}`)
      return svc
    } catch (err) {
      if (gen !== generation || signal.aborted) return null
      if (err?.code === "EADDRINUSE") {
        state = "takeover"
        // 首次 ensure 不等待后台探测与重连调度；后台接管路径等待当轮 enterTakeover 完成
        const takeover = enterTakeover(gen, port, signal)
        if (awaitTakeover) await takeover
        else void takeover
        return null
      }
      state = "idle"
      reportedHolder = null
      foreignAttempt = 0
      safeLog(`service error port=${port} code=${safeCode(err)}`)
      return null
    }
  }

  function ensure(rawOptions) {
    latestOptions = rawOptions
    const port = options(rawOptions).port
    if (targetPort === port) {
      if (state === "starting") return initialPromise
      if (state === "listening") return Promise.resolve(server)
      if (state === "takeover") return Promise.resolve(null)
    }

    if (targetPort !== null && targetPort !== port && state !== "idle") {
      safeLog(`service switch from=${targetPort} to=${port}`)
    }

    generation++
    const gen = generation
    clearTimer()
    controller?.abort()
    controller = new AbortController()
    const signal = controller.signal
    detachServer()

    targetPort = port
    state = "starting"
    reportedHolder = null
    foreignAttempt = 0

    const attempt = (async () => {
      // 只有重新绑定同一个正在关闭的端口时才等待关闭完成；跨端口切换不互相阻塞
      const pendingClose = closingByPort.get(port)
      if (pendingClose) await pendingClose
      return bindOnce(gen, port, signal, { awaitTakeover: false })
    })()

    initialPromise = attempt
    return attempt
  }

  async function stop() {
    generation++
    clearTimer()
    controller?.abort()
    controller = null
    targetPort = null
    state = "idle"
    initialPromise = null
    reportedHolder = null
    foreignAttempt = 0
    const ownClose = detachServer()
    await Promise.all([ownClose, ...closingByPort.values()])
  }

  function status() {
    return {
      state,
      port: server?.port ?? targetPort,
      listening: state === "listening",
    }
  }

  return { ensure, stop, status }
}

const defaultLifecycle = createLifecycle()
export const ensureService = (rawOptions) => defaultLifecycle.ensure(rawOptions)
export const stopService = () => defaultLifecycle.stop()
