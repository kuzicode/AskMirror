import test from "node:test"
import assert from "node:assert/strict"
import { timerCommand, countdown } from "../web/timer.mjs"
import { withStream, record, localVoice, waitAbortable } from "../web/media.mjs"

test("local timer understands bounded Chinese commands without acting on questions", () => {
  for (const [input, seconds] of [
    ["计时 30 秒", 30], ["倒计时十分钟。", 600],
    ["帮我设置计时两分钟", 120], ["计时一十二秒钟", 12], ["计时60分", 3600],
    ["计时 1 分 30 秒", 90], ["倒计时两分半", 150], ["30 秒倒计时", 30],
    ["定个三分钟倒计时", 180], ["倒计时半分钟", 30], ["半分钟倒计时", 30]
  ]) {
    assert.deepEqual(timerCommand(input), { seconds })
  }
  assert.equal(countdown(125), "02:05")
  assert.deepEqual(timerCommand("取消计时"), { stop: true })
  assert.deepEqual(timerCommand("帮我停止倒计时"), { stop: true })
  assert.deepEqual(timerCommand("计时 0 秒"), { invalid: true })
  assert.deepEqual(timerCommand("计时 61 分钟"), { invalid: true })
  assert.equal(timerCommand("怎么计时 30 秒？"), null)
  assert.equal(timerCommand("30 秒倒计时怎么用"), null)
})

test("warmup wait resolves and aborts cleanly", async () => {
  const ok = new AbortController()
  await waitAbortable(10, ok.signal)
  const cancel = new AbortController()
  const pending = waitAbortable(5000, cancel.signal)
  cancel.abort()
  await assert.rejects(pending, { name: "AbortError" })
})

function fixture() {
  const permission = Promise.withResolvers()
  const state = { stopped:0, getUserMedia: () => permission.promise }
  const track = { stop() { state.stopped++ } }
  state.grant = () => permission.resolve({getTracks: () => [track]})
  return state
}

test("tracks end on success, capture failure and late permission", async () => {
  for (const outcome of ["success", "failure", "late"]) {
    const device = fixture()
    const job = new AbortController()
    const capture = withStream({video:true}, job.signal, () => {
      if (outcome === "failure") throw new Error("capture failed")
      return "frame"
    }, device)
    if (outcome === "late") job.abort()
    device.grant()
    if (outcome === "success") assert.equal(await capture,"frame")
    else await assert.rejects(capture, outcome === "late" ? {name:"AbortError"} : /capture failed/)
    assert.equal(device.stopped,1)
  }
})

test("permission denial propagates", async () => {
  const denied = {getUserMedia: () => Promise.reject(new DOMException("denied","NotAllowedError"))}
  await assert.rejects(withStream({audio:true}, new AbortController().signal, () => assert.fail(), denied), {name:"NotAllowedError"})
})

function fakeMicrophone(t,device,implementation) {
  const saved = Object.getOwnPropertyDescriptor(globalThis,"navigator")
  const recorder = Object.getOwnPropertyDescriptor(globalThis,"MediaRecorder")
  t.after(() => {
    if (saved) Object.defineProperty(globalThis,"navigator",saved)
    else delete globalThis.navigator
    if (recorder) Object.defineProperty(globalThis,"MediaRecorder",recorder)
    else delete globalThis.MediaRecorder
  })
  Object.defineProperty(globalThis,"navigator",{configurable:true,value:{mediaDevices:device}})
  globalThis.MediaRecorder = implementation
}

test("releasing before permission never starts recording or leaves a track open", async t => {
  const device = fixture()
  const held = new AbortController()
  const job = new AbortController()
  let attempts = 0
  fakeMicrophone(t,device,class {
    static isTypeSupported() {return true}
    constructor() {attempts++; assert.fail("recording started after release")}
  })
  const capture = record(job.signal,held.signal)
  held.abort()
  await assert.rejects(capture,{name:"AbortError"})
  device.grant()
  await new Promise(resolve => setImmediate(resolve))
  assert.equal(device.stopped,1)
  assert.equal(attempts,0)
})

for (const operation of ["release","cancel"]) {
  test(`audio ${operation} stops the microphone and only release returns data`, async t => {
    const device = fixture()
    const held = new AbortController()
    const job = new AbortController()
    const started = Promise.withResolvers()
    fakeMicrophone(t,device,class {
      static isTypeSupported(type) {return type === "audio/webm"}
      start() {this.state = "recording"; started.resolve()}
      stop() {
        assert.equal(this.state,"recording")
        this.state = "inactive"
        this.ondataavailable({data:new Blob(["synthetic"])})
        this.onstop()
      }
    })
    device.grant()
    const result = record(job.signal,held.signal)
    await started.promise
    if (operation === "release") {
      held.abort()
      const blob = await result
      assert.equal(blob.type,"audio/webm")
      assert.equal(await blob.text(),"synthetic")
    } else {
      job.abort()
      await assert.rejects(result,{name:"AbortError"})
    }
    assert.equal(device.stopped,1)
  })
}

test("speech synthesis never falls back to a remote voice", t => {
  const voices = [{lang:"zh-CN",localService:false},{lang:"en-US",localService:true}]
  const saved = Object.getOwnPropertyDescriptor(globalThis,"speechSynthesis")
  t.after(() => {
    if (saved) Object.defineProperty(globalThis,"speechSynthesis",saved)
    else delete globalThis.speechSynthesis
  })
  globalThis.speechSynthesis = { getVoices: () => voices }
  assert.equal(localVoice(),undefined)
  voices.push({lang:"zh-CN",localService:true})
  assert.equal(localVoice(),voices[2])
})

test("timer never joins the digits of a decimal duration", () => {
  assert.deepEqual(timerCommand("计时 1.5 分钟。"), { seconds: 90 })
  assert.deepEqual(timerCommand("1点25分钟倒计时"), { seconds: 75 })
  assert.deepEqual(timerCommand("计时1.5秒"), { invalid: true })
  assert.deepEqual(timerCommand("计时60.1分钟"), { invalid: true })
  assert.deepEqual(timerCommand("计时1,5分钟"), { invalid: true })
})
