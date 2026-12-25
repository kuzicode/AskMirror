import test from "node:test"
import assert from "node:assert/strict"
import { conversation, startDialogue } from "../web/dialogue.mjs"
import { pages } from "../web/magic.mjs"

test("slow model startup gets a separate deadline from live microphone heartbeats", async t => {
  const saved = Object.getOwnPropertyDescriptor(globalThis, "document")
  globalThis.document = { hidden: false }
  t.after(() => {
    if (saved) Object.defineProperty(globalThis, "document", saved)
    else delete globalThis.document
  })
  let tick, signal, source
  t.mock.method(globalThis, "setTimeout", (fn, ms) => (tick = { fn, ms }))
  t.mock.method(globalThis, "clearTimeout", timer => { if (timer) timer.cancelled = true })
  t.mock.method(globalThis, "fetch", async (url, options) => {
    signal = options.signal
    return new Response(new ReadableStream({ start(controller) { source = controller } }))
  })
  const listener = startDialogue({ id: "test", indicator() {}, render() {}, local() {} })
  const initial = tick
  assert.equal(initial.ms, 30000)
  assert.equal(signal.aborted, false)
  source.enqueue(new TextEncoder().encode('{"state":"ready"}\n'))
  await new Promise(resolve => setImmediate(resolve))
  assert.ok(initial.cancelled)
  assert.equal(tick.ms, 12000)
  tick.fn()
  assert.ok(signal.aborted)
  listener.pause()
  source.close()
  await new Promise(resolve => setImmediate(resolve))
})

test("hands-free follow-ups, four-turn bound and clean reactivation", async () => {
  const calls = [], shown = []
  const dialog = conversation({
    ask: async (q, signal, partial) => { calls.push(q); partial("月"); return "月光" },
    local: t => t === "计时" ? "已设置" : null,
    render: stage => shown.push(stage)
  })
  const speak = text => dialog.event({ state: "question", text })
  await speak("未唤醒")
  dialog.event({ state: "wake" })
  dialog.event({ state: "speech" })
  await speak("计时")
  assert.equal(calls.length, 0)
  for (let i = 0; i < 6; i++) await speak("问题" + i)
  assert.deepEqual(calls[1].history, [{ question: "问题0", answer: "月光" }])
  assert.equal(calls[5].history.length, 4)
  assert.equal(calls[5].history[0].question, "问题1")
  assert.deepEqual(shown.slice(0, 6), ["wake","speech","answer","thinking","partial","answer"])
  dialog.event({ state: "exit" })
  dialog.event({ state: "wake" })
  await speak("重新开始")
  assert.deepEqual(calls.at(-1).history, [])
})

test("interrupt and exit suppress late replies and cancel network tasks", async () => {
  const shown = [], requests = []
  const dialog = conversation({
    local: () => null, render: (...args) => shown.push(args),
    ask: (q, signal, partial) => new Promise(resolve => requests.push({ resolve, signal, partial }))
  })
  dialog.event({ state:"wake" })
  const first = dialog.event({ state:"question", text:"第一" })
  const second = dialog.event({ state:"question", text:"第二" })
  assert.ok(requests[0].signal.aborted)
  dialog.exit()
  for (const r of requests) {
    assert.ok(r.signal.aborted)
    r.partial("晚到"); r.resolve("晚到")
  }
  await Promise.all([first, second])
  assert.equal(shown.at(-1)[0], "idle")
  assert.ok(!shown.flat().includes("晚到"))
})

test("long subtitles rotate without lost characters or leading punctuation", () => {
  const sentence = "请放心，我会守好这面镜子。有事随时唤我。"
  const next = "今晚的月亮很美，明天也会是个好天气。"
  assert.deepEqual(pages(sentence + next), [sentence, next])
  for (const text of ["月光", "星".repeat(70), "月".repeat(30)+"，风吹过山谷。"+"云".repeat(35), "🌙".repeat(46)]) {
    const parts = pages(text)
    assert.equal(parts.join(""), text)
    assert.ok(parts.every(p => Array.from(p).length <= 31 && !/^[，。]/.test(p)))
  }
})

test("real tool progress updates the mirror and stops on exit", async () => {
  const rendered = []
  let later
  const chat = conversation({
    render: (...args) => rendered.push(args), local: () => null,
    ask: async (_query, _signal, _chunk, progress) => {
      later = progress
      progress("我去查一查")
      return "今天有雨。"
    }
  })
  chat.event({ state: "wake" })
  await chat.event({ state: "question", text: "查一下" })
  assert.deepEqual(rendered.at(-2), ["thinking", "我去查一查"])
  chat.exit()
  later("不能再出现")
  assert.equal(rendered.at(-1)[0], "idle")
})

test("hearing preview and thinking process steps render and clear on answer", async () => {
  const rendered = []
  const chat = conversation({
    render: (...args) => rendered.push(args), local: () => null, office: true,
    ask: async (_query, _signal, chunk, progress) => {
      progress("正在理清思路…", "step")
      progress("我在本地查一下", "thinking")
      progress("本地核对完了，正在整理回答…", "step_done")
      chunk("杭州")
      return "杭州多云11度。"
    }
  })
  chat.event({ state: "wake" })
  chat.event({ state: "hearing", text: "浙江省杭州市" })
  await chat.event({ state: "question", text: "浙江省杭州市的天气" })
  assert.deepEqual(rendered[1], ["hearing", "浙江省杭州市"])
  assert.deepEqual(rendered[3], ["step", "正在理清思路…"])
  assert.deepEqual(rendered[4], ["thinking", "我在本地查一下"])
  assert.deepEqual(rendered[5], ["step_done", "本地核对完了，正在整理回答…"])
  assert.deepEqual(rendered.at(-1), ["answer", "杭州多云11度。"])
})
