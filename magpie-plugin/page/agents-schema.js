// Agent 声明式注册 Schema：零外部依赖、零构建，供 Bun 运行时（message / hub /
// options / service / toast）与无网络沙箱配置页（page/app.js）共同加载。
// 新增或调整内置 hook Agent 时只需维护此处；跨端一致性由 contracts/magpie-event-v1.json 守卫。
(function (root) {
  "use strict"

  var HOOK_AGENTS = Object.freeze([
    Object.freeze({
      id: "claude",
      name: "Claude Code",
      aliases: Object.freeze(["claude_code"]),
      hookReportsFailure: true,
      toast: Object.freeze({ suffix: ".Claude", name: "Claude Notify", icon: "claude.png" })
    }),
    Object.freeze({
      id: "codex",
      name: "Codex",
      aliases: Object.freeze([]),
      hookReportsFailure: false,
      toast: Object.freeze({ suffix: ".Codex", name: "Codex Notify", icon: "codex.png" })
    }),
    Object.freeze({
      id: "omo",
      name: "Oh My OpenCode",
      aliases: Object.freeze([]),
      hookReportsFailure: true,
      toast: Object.freeze({ suffix: ".OMO", name: "OMO Notify", icon: "omo.png" })
    }),
    Object.freeze({
      id: "zcode",
      name: "ZCode",
      aliases: Object.freeze([]),
      hookReportsFailure: false,
      toast: Object.freeze({ suffix: ".ZCode", name: "ZCode Notify", icon: "zcode.png" })
    }),
    Object.freeze({
      id: "grok",
      name: "Grok",
      aliases: Object.freeze([]),
      hookReportsFailure: true,
      toast: Object.freeze({ suffix: ".Grok", name: "Grok Notify", icon: "grok.png" })
    }),
    Object.freeze({
      id: "droid",
      name: "Droid",
      aliases: Object.freeze([]),
      hookReportsFailure: false,
      toast: Object.freeze({ suffix: ".Droid", name: "Droid Notify", icon: "droid.png" })
    }),
    Object.freeze({
      id: "antigravity",
      name: "Antigravity",
      aliases: Object.freeze(["agy"]),
      hookReportsFailure: true,
      toast: Object.freeze({ suffix: ".Antigravity", name: "Antigravity Notify", icon: "antigravity.png" })
    })
  ])

  var GATEWAY_AGENT_NAMES = Object.freeze({
    "claude-desktop": "Claude Desktop",
    gemini: "Gemini CLI",
    opencode: "OpenCode",
    qwen: "Qwen Code",
    crush: "Crush",
    goose: "Goose",
    cursor: "Cursor",
    kimi: "Kimi Code",
    pi: "Pi"
  })

  var HOOK_AGENT_IDS = Object.freeze(HOOK_AGENTS.map(function (a) { return a.id }))
  var HOOK_REPORTS_FAILURE_AGENTS = Object.freeze(
    HOOK_AGENTS.filter(function (a) { return a.hookReportsFailure }).map(function (a) { return a.id })
  )

  var ALIAS_TO_ID = {}
  var AGENT_NAMES = Object.assign({}, GATEWAY_AGENT_NAMES)
  var TOAST_IDENTITIES = {}
  for (var i = 0; i < HOOK_AGENTS.length; i++) {
    var ag = HOOK_AGENTS[i]
    AGENT_NAMES[ag.id] = ag.name
    if (ag.toast) TOAST_IDENTITIES[ag.id] = ag.toast
    for (var j = 0; j < ag.aliases.length; j++) {
      ALIAS_TO_ID[ag.aliases[j]] = ag.id
    }
  }
  Object.freeze(ALIAS_TO_ID)
  Object.freeze(AGENT_NAMES)
  Object.freeze(TOAST_IDENTITIES)

  function normalizeAgentId(agent) {
    var a = String(agent == null ? "" : agent).trim().toLowerCase()
    return ALIAS_TO_ID[a] || a
  }

  var api = Object.freeze({
    HOOK_AGENTS: HOOK_AGENTS,
    HOOK_AGENT_IDS: HOOK_AGENT_IDS,
    HOOK_REPORTS_FAILURE_AGENTS: HOOK_REPORTS_FAILURE_AGENTS,
    AGENT_NAMES: AGENT_NAMES,
    TOAST_IDENTITIES: TOAST_IDENTITIES,
    normalizeAgentId: normalizeAgentId
  })

  if (typeof module !== "undefined" && module.exports) module.exports = api
  if (root) root.AgentNotifyAgents = api
})(typeof globalThis !== "undefined" ? globalThis : typeof window !== "undefined" ? window : null)
