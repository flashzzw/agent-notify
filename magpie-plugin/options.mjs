// 插件选项：唯一的一份配置，存在 magpie 的 plugins.json 里，由配置页或
// `magpie plugin options` 修改。这里只做归一化，任何输入都不会抛错。
// 渠道与事件默认值、归一化与校验规则全部来自共享 schema（page/{channels,events}-schema.js）。
import channelSchemaModule from "./page/channels-schema.js"
import eventSchemaModule from "./page/events-schema.js"
import agentSchemaModule from "./page/agents-schema.js"

const {
  CHANNEL_SCHEMAS,
  defaultChannels,
  normalizeChannels,
  validateChannel,
  isChannelActive,
} = channelSchemaModule

const { EVENTS, DEFAULT_EVENTS } = eventSchemaModule
const { normalizeAgentId } = agentSchemaModule

export { EVENTS }

export const DEFAULT_PORT = 3497

export const defaults = {
  enabled: true,
  port: DEFAULT_PORT,
  lang: "zh",
  channels: defaultChannels(),
  events: [...DEFAULT_EVENTS],
  agents: [],
  minSeconds: 0,
  cooldownSeconds: 30,
  dedupeSeconds: 10,
  includeText: true,
  maxTextLength: 200,
  failureHoldSeconds: 60,
  accounts: true,
  accountCooldownMinutes: 60,
  allOrigins: false,
}

const isObj = (v) => v !== null && typeof v === "object" && !Array.isArray(v)
const num = (v, fallback, min, max) => {
  const n = Number(v)
  return Number.isFinite(n) ? Math.max(min, Math.min(max, n)) : fallback
}
const list = (v) => Array.isArray(v) ? v.map(String).map((s) => s.trim()).filter(Boolean)
  : typeof v === "string" && v ? v.split(",").map((s) => s.trim()).filter(Boolean) : null

export { CHANNEL_SCHEMAS, validateChannel }

export function options(raw) {
  const r = isObj(raw) ? raw : {}
  return {
    enabled: r.enabled !== false,
    port: Math.trunc(num(r.port, DEFAULT_PORT, 1, 65535)) || DEFAULT_PORT,
    lang: r.lang === "en" ? "en" : "zh",
    channels: normalizeChannels(r.channels),
    events: (list(r.events) ?? defaults.events).filter((e) => EVENTS.includes(e)),
    agents: [...new Set((list(r.agents) ?? []).map(normalizeAgentId).filter(Boolean))],
    minSeconds: num(r.minSeconds, defaults.minSeconds, 0, 24 * 3600),
    cooldownSeconds: num(r.cooldownSeconds, defaults.cooldownSeconds, 0, 3600),
    dedupeSeconds: num(r.dedupeSeconds, defaults.dedupeSeconds, 0, 3600),
    includeText: r.includeText !== false,
    maxTextLength: Math.trunc(num(r.maxTextLength, defaults.maxTextLength, 0, 2000)),
    failureHoldSeconds: num(r.failureHoldSeconds, defaults.failureHoldSeconds, 0, 600),
    accounts: r.accounts !== false,
    accountCooldownMinutes: num(r.accountCooldownMinutes, defaults.accountCooldownMinutes, 0, 24 * 60),
    allOrigins: r.allOrigins === true,
  }
}

// 实际会发送的渠道名：总开关关闭时为空；单个渠道需同时满足用户开启且配置合法。
export function activeChannels(o) {
  if (!o?.enabled) return []
  return CHANNEL_SCHEMAS
    .filter((schema) => isChannelActive(schema, o.channels?.[schema.id]))
    .map((schema) => schema.id)
}
