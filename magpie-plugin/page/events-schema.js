// Event 声明式注册 Schema：零外部依赖、零构建，供 Bun 运行时（options / service /
// message / hub）与无网络沙箱配置页（page/app.js）共同加载。
// 新增或调整事件时只需维护此处；跨端一致性由 contracts/magpie-event-v1.json 守卫。
(function (root) {
  "use strict"

  var EVENT_SCHEMAS = Object.freeze([
    Object.freeze({
      id: "permission_required",
      defaultEnabled: true,
      hookOnly: true,
      timed: false,
      turnEnd: false,
      toastExpirationSeconds: 1800,
      toastUrgentEligible: true,
      emoji: "🔐",
      notifyLabel: Object.freeze({ zh: "等待授权", en: "needs approval" }),
      pageLabel: Object.freeze({ zh: "等待授权", en: "Needs approval" })
    }),
    Object.freeze({
      id: "input_required",
      defaultEnabled: true,
      hookOnly: true,
      timed: false,
      turnEnd: false,
      toastExpirationSeconds: 1800,
      toastUrgentEligible: true,
      emoji: "⌨️",
      notifyLabel: Object.freeze({ zh: "等待输入", en: "needs input" }),
      pageLabel: Object.freeze({ zh: "等待输入", en: "Needs input" })
    }),
    Object.freeze({
      id: "run_completed",
      defaultEnabled: true,
      hookOnly: false,
      timed: true,
      turnEnd: true,
      toastExpirationSeconds: 300,
      toastUrgentEligible: false,
      emoji: "✅",
      notifyLabel: Object.freeze({ zh: "完成", en: "done" }),
      pageLabel: Object.freeze({ zh: "回合完成", en: "Turn done" })
    }),
    Object.freeze({
      id: "run_failed",
      defaultEnabled: true,
      hookOnly: false,
      timed: true,
      turnEnd: true,
      toastExpirationSeconds: 900,
      toastUrgentEligible: true,
      emoji: "❌",
      notifyLabel: Object.freeze({ zh: "失败", en: "failed" }),
      pageLabel: Object.freeze({ zh: "回合失败", en: "Turn failed" })
    }),
    Object.freeze({
      id: "run_interrupted",
      defaultEnabled: false,
      hookOnly: true,
      timed: true,
      turnEnd: false,
      toastExpirationSeconds: 120,
      toastUrgentEligible: false,
      emoji: "🛑",
      notifyLabel: Object.freeze({ zh: "已中断", en: "interrupted" }),
      pageLabel: Object.freeze({ zh: "运行中断", en: "Interrupted" })
    }),
    Object.freeze({
      id: "subagent_completed",
      defaultEnabled: false,
      hookOnly: true,
      timed: true,
      turnEnd: false,
      toastExpirationSeconds: 180,
      toastUrgentEligible: false,
      emoji: "🤖",
      notifyLabel: Object.freeze({ zh: "子代理完成", en: "subagent done" }),
      pageLabel: Object.freeze({ zh: "子代理完成", en: "Subagent done" })
    }),
    Object.freeze({
      id: "tool_failed",
      defaultEnabled: false,
      hookOnly: true,
      timed: false,
      turnEnd: false,
      toastExpirationSeconds: 600,
      toastUrgentEligible: false,
      emoji: "⚠️",
      notifyLabel: Object.freeze({ zh: "工具失败", en: "tool failed" }),
      pageLabel: Object.freeze({ zh: "工具失败", en: "Tool failed" })
    })
  ])

  var SPECIAL_EVENTS = Object.freeze({
    test: Object.freeze({
      emoji: "🔔",
      toastExpirationSeconds: 60,
      toastUrgentEligible: false,
      notifyLabel: Object.freeze({ zh: "测试通知", en: "test" })
    }),
    account: Object.freeze({
      emoji: "⚠️",
      toastExpirationSeconds: 1800,
      toastUrgentEligible: true,
      notifyLabel: Object.freeze({ zh: "账号提醒", en: "account" })
    })
  })

  var EVENTS = []
  var DEFAULT_EVENTS = []
  var TIMED_EVENTS = []
  var TURN_END_EVENTS = []
  var URGENT_EVENTS = []
  var EVENT_TOAST_EXPIRATION = {}
  var EVENT_EMOJI = {}
  var NOTIFY_ZH = {}
  var NOTIFY_EN = {}
  var GATEWAY_PAGE_ITEMS = []
  var HOOK_PAGE_ITEMS = []

  for (var i = 0; i < EVENT_SCHEMAS.length; i++) {
    var s = EVENT_SCHEMAS[i]
    EVENTS.push(s.id)
    if (s.defaultEnabled) DEFAULT_EVENTS.push(s.id)
    if (s.timed) TIMED_EVENTS.push(s.id)
    if (s.turnEnd) TURN_END_EVENTS.push(s.id)
    if (s.toastUrgentEligible) URGENT_EVENTS.push(s.id)
    EVENT_TOAST_EXPIRATION[s.id] = s.toastExpirationSeconds
    EVENT_EMOJI[s.id] = s.emoji
    NOTIFY_ZH[s.id] = s.notifyLabel.zh
    NOTIFY_EN[s.id] = s.notifyLabel.en
    if (s.hookOnly) HOOK_PAGE_ITEMS.push(s)
    else GATEWAY_PAGE_ITEMS.push(s)
  }

  EVENT_EMOJI.test = SPECIAL_EVENTS.test.emoji
  EVENT_EMOJI.account = SPECIAL_EVENTS.account.emoji
  EVENT_TOAST_EXPIRATION.test = SPECIAL_EVENTS.test.toastExpirationSeconds
  EVENT_TOAST_EXPIRATION.account = SPECIAL_EVENTS.account.toastExpirationSeconds
  if (SPECIAL_EVENTS.account.toastUrgentEligible) URGENT_EVENTS.push("account")
  NOTIFY_ZH.test = SPECIAL_EVENTS.test.notifyLabel.zh
  NOTIFY_EN.test = SPECIAL_EVENTS.test.notifyLabel.en
  NOTIFY_ZH.account = SPECIAL_EVENTS.account.notifyLabel.zh
  NOTIFY_EN.account = SPECIAL_EVENTS.account.notifyLabel.en

  var WIRE_EVENT_KINDS = EVENTS.concat(["turn_started", "test"])
  var EVENT_PAGE_ITEMS = GATEWAY_PAGE_ITEMS.concat(HOOK_PAGE_ITEMS)

  var api = Object.freeze({
    EVENT_SCHEMAS: EVENT_SCHEMAS,
    SPECIAL_EVENTS: SPECIAL_EVENTS,
    EVENTS: Object.freeze(EVENTS),
    DEFAULT_EVENTS: Object.freeze(DEFAULT_EVENTS),
    WIRE_EVENT_KINDS: Object.freeze(WIRE_EVENT_KINDS),
    TIMED_EVENTS: Object.freeze(TIMED_EVENTS),
    TURN_END_EVENTS: Object.freeze(TURN_END_EVENTS),
    URGENT_EVENTS: Object.freeze(URGENT_EVENTS),
    EVENT_TOAST_EXPIRATION: Object.freeze(EVENT_TOAST_EXPIRATION),
    EVENT_EMOJI: Object.freeze(EVENT_EMOJI),
    EVENT_NOTIFY_LABELS: Object.freeze({
      zh: Object.freeze(NOTIFY_ZH),
      en: Object.freeze(NOTIFY_EN)
    }),
    EVENT_PAGE_ITEMS: Object.freeze(EVENT_PAGE_ITEMS)
  })

  if (typeof module === "object" && module && module.exports) {
    module.exports = api
  } else if (root) {
    root.AgentNotifyEvents = api
  }
})(typeof globalThis !== "undefined" ? globalThis : typeof window !== "undefined" ? window : this)
