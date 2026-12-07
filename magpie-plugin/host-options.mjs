// magpie 私有 plugins.json 的配置读取 adapter。
//
// magpie 把每个插件的选项存在配置目录的 plugins.json（{ plugins: [{ spec, options }] }）。
// 选项修改后，宿主要到下一个网关请求才重启；只靠 hook 上报、不走网关的 Agent 等不到
// 那一刻，所以本地服务每次处理上报时经由本 adapter 读取最新选项（带缓存）。
// 读不到或格式不符时返回 undefined，由调用方退回宿主最近给的那份选项。
// 未来 magpie 若提供官方选项订阅，只替换这一处 adapter 即可。
import { readFile, stat } from "node:fs/promises"
import { homedir } from "node:os"
import { join } from "node:path"
import { fileURLToPath } from "node:url"

export const PACKAGE = "agent-notify-magpie"
export const REPO_SLUG = "flashzzw/agent-notify"
const SELF = fileURLToPath(new URL(".", import.meta.url))
const SUBDIR_SUFFIX = "/magpie-plugin"
const REPO_SPEC_RE = new RegExp(
  `^(?:github:|(?:git\\+)?https?://github\\.com/)${REPO_SLUG}(?:\\.git)?/?(?:#[^\\s]+)?$`,
  "i",
)

const norm = (p) => String(p ?? "").replace(/\\/g, "/").replace(/\/+$/, "").replace(/^\/+/, "").toLowerCase()

function repoRootOf(selfNorm) {
  return selfNorm.endsWith(SUBDIR_SUFFIX) ? selfNorm.slice(0, -SUBDIR_SUFFIX.length) : ""
}

function matchesSpec(spec, selfNorm) {
  const raw = String(spec ?? "").trim()
  if (!raw) return false
  if (raw === PACKAGE || raw.startsWith(`${PACKAGE}@`)) return true
  if (REPO_SPEC_RE.test(raw)) return true
  if (!selfNorm) return false
  const specNorm = norm(raw)
  if (specNorm === selfNorm) return true
  const rootNorm = repoRootOf(selfNorm)
  return Boolean(rootNorm) && specNorm === rootNorm
}

export const magpieConfigDir = (env = process.env, home = homedir()) =>
  join(env.XDG_CONFIG_HOME?.trim() || join(home, ".config"), "magpie")

async function readPluginsOptions(file, selfNorm, prevCache) {
  try {
    const info = await stat(file)
    if (
      prevCache &&
      prevCache.file === file &&
      prevCache.selfNorm === selfNorm &&
      prevCache.mtimeMs === info.mtimeMs &&
      prevCache.size === info.size
    ) {
      return { value: prevCache.value, cache: prevCache }
    }
    const list = JSON.parse(await readFile(file, "utf8"))?.plugins
    const mine = Array.isArray(list)
      ? list.find((p) => matchesSpec(typeof p === "string" ? p : p?.spec, selfNorm))
      : undefined
    const value =
      mine && typeof mine === "object" && mine.options && typeof mine.options === "object" && !Array.isArray(mine.options)
        ? mine.options
        : undefined
    return { value, cache: { file, selfNorm, mtimeMs: info.mtimeMs, size: info.size, value } }
  } catch {
    return { value: undefined, cache: null }
  }
}

// 创建隔离缓存的配置读取器：按 file + mtimeMs + size 缓存，读错或文件消失时清缓存。
export function createHostOptions({ dir, self = SELF } = {}) {
  const selfNorm = norm(self)
  let cached = null // { file, selfNorm, mtimeMs, size, value }

  async function read() {
    const file = join(dir ?? magpieConfigDir(), "plugins.json")
    const res = await readPluginsOptions(file, selfNorm, cached)
    cached = res.cache
    return res.value
  }

  return {
    read,
    clear() { cached = null },
  }
}

// 兼容入口：按 (file, self) 单槽缓存，避免同目录切换 self 时命中旧值。
let sharedCache = null // { file, selfNorm, mtimeMs, size, value }
export async function storedOptions(dir = magpieConfigDir(), self = SELF) {
  const file = join(dir, "plugins.json")
  const res = await readPluginsOptions(file, norm(self), sharedCache)
  sharedCache = res.cache
  return res.value
}
