import test from "node:test"
import assert from "node:assert/strict"
import { greetingPool, pickGreeting, formatPrice, formatChange, clampReplyText } from "../web/greetings.mjs"

test("greeting pools follow time of day and optional weather linkage", () => {
  const morning = greetingPool(8)
  assert.ok(morning.includes("早安，昨晚睡得可好？"))
  assert.ok(morning.includes("你好呀，今天过得怎么样？"))

  const afternoon = greetingPool(15, "clear")
  assert.ok(afternoon.includes("下午好，记得喝口水"))
  assert.ok(afternoon.includes("今天天气不错"))

  const nightRain = greetingPool(23, "rain")
  assert.ok(nightRain.includes("晚上好，今天辛苦了"))
  assert.ok(nightRain.includes("外面有雨，出门记得带伞"))
})

test("pickGreeting never repeats the immediately previous greeting", () => {
  let prev = ""
  for (let i = 0; i < 50; i++) {
    const next = pickGreeting({ hour: 9, weatherCondition: "rain", previous: prev })
    assert.notEqual(next, prev)
    prev = next
  }
})

test("market formatting renders monochrome symbols and tabular numbers", () => {
  assert.equal(formatPrice(3412.58), "3,412.58")
  assert.equal(formatPrice(98420, "$"), "$98,420")
  assert.equal(formatPrice(123.45, "$"), "$123.45")
  assert.equal(formatChange(0.82, "up"), "▲ 0.82%")
  assert.equal(formatChange(-0.61, "down"), "▼ 0.61%")
  assert.equal(formatChange(0, "flat"), "— 0.00%")
})

test("clampReplyText keeps short replies and truncates overly long text cleanly", () => {
  assert.equal(clampReplyText("今天多云，出门不用带伞。"), "今天多云，出门不用带伞。")
  const longText = "第一句很短。".repeat(25)
  const clamped = clampReplyText(longText, 70)
  assert.ok(Array.from(clamped).length <= 70)
  assert.ok(clamped.endsWith("。"))
  const noPunct = "字".repeat(120)
  const ellipsis = clampReplyText(noPunct, 70)
  assert.equal(Array.from(ellipsis).length, 70)
  assert.ok(ellipsis.endsWith("…"))
})

test("default reply limit is 70 characters and three sentences, excluding decimal points", () => {
  assert.equal(clampReplyText("字".repeat(100)), "字".repeat(69) + "…")
  assert.equal(clampReplyText("版本 1.2.3。约 2.4 升。好了。结束。"), "版本 1.2.3。约 2.4 升。好了。")
})

test("dashboard marks demo and stale data independently of the chat route", async () => {
  const { dataNote } = await import("../web/dashboard.mjs")
  const row = { updatedAt: new Date(2026, 11, 21, 9, 31).toISOString() }
  assert.equal(dataNote([row], false, false), "")
  assert.equal(dataNote([row], true, false), "演示")
  assert.equal(dataNote([row], true, true), "演示 · 已断连")
  assert.match(dataNote([row], false, true), /已断连.*09:31/)
  assert.match(dataNote([row, { ...row, stale: true }], false, false), /部分未更新.*09:31/)
})

test("kiosk greets the person naturally, even late at night", () => {
  const choose = (hour, random) => pickGreeting({ hour, mirror: true, random: () => random })
  assert.equal(choose(2, 0), "夜深了，早点歇息吧")
  assert.equal(choose(8, 0), "早安，愿今天顺心")
  assert.equal(choose(18, 0), "晚上好，辛苦啦")
  for (let hour = 0; hour < 24; hour++) {
    for (const n of [0,.4,.9]) assert.doesNotMatch(choose(hour,n),/待机|就绪|系统|模式|老伙计|主人|老板|boss/i)
  }
})
