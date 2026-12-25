import test from "node:test"
import assert from "node:assert/strict"
import {
  TARGET_SAMPLE_RATE,
  computeRms,
  downsampleTo16k,
  trimSilence,
  encodeWav16k,
  createSilenceDetector,
  captureSpeech,
  SilentAudioError
} from "../web/audio.mjs"

test("downsampleTo16k converts 48kHz audio to 16kHz cleanly", () => {
  const input = new Float32Array(4800)
  for (let i = 0; i < input.length; i++) input[i] = 0.5
  const out = downsampleTo16k([input.subarray(0, 2400), input.subarray(2400)], 48000)
  assert.equal(out.length, 1600)
  assert.ok(Math.abs(out[0] - 0.5) < 1e-5)
  assert.ok(Math.abs(out[1599] - 0.5) < 1e-5)
})

test("encodeWav16k writes valid RIFF/WAVE 16kHz mono PCM header and clamped samples", () => {
  const samples = new Float32Array([0, 0.5, -0.5, 2.0, -2.0])
  const bytes = encodeWav16k(samples, TARGET_SAMPLE_RATE)
  assert.equal(bytes.length, 44 + samples.length * 2)
  assert.equal(Buffer.from(bytes.subarray(0, 4)).toString("ascii"), "RIFF")
  assert.equal(Buffer.from(bytes.subarray(8, 12)).toString("ascii"), "WAVE")
  const view = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength)
  assert.equal(view.getUint16(20, true), 1)
  assert.equal(view.getUint16(22, true), 1)
  assert.equal(view.getUint32(24, true), 16000)
  assert.equal(view.getUint16(34, true), 16)
  assert.equal(view.getUint32(40, true), samples.length * 2)
  assert.equal(view.getInt16(44, true), 0)
  assert.equal(view.getInt16(44 + 6, true), 0x7fff)
  assert.equal(view.getInt16(44 + 8, true), -0x8000)
})

test("trimSilence removes long silent margins while preserving speech padding", () => {
  const samples = new Float32Array(16000 * 3) // 3s total
  for (let i = 16000; i < 24000; i++) samples[i] = Math.sin(i * 0.1) * 0.2 // 0.5s speech in middle
  const trimmed = trimSilence(samples, { sampleRate: 16000, threshold: 0.01, padMs: 200 })
  assert.ok(trimmed.length > 8000 && trimmed.length < 18000)
  assert.equal(trimSilence(new Float32Array(16000)).length, 0)
})

test("silence detector stops after speech followed by pause and adapts to fan noise floor", () => {
  const det = createSilenceDetector({ calibrationMs: 200, silenceMs: 1000, noSpeechMs: 5000, maxMs: 15000 })
  // 200ms steady fan noise floor (RMS 0.01)
  for (let i = 0; i < 4; i++) assert.equal(det.push(0.01, 50, { autoStop: true }).stopReason, null)
  assert.ok(det.threshold() >= 0.024 && det.threshold() <= 0.026)

  // 400ms speech well above adapted floor
  for (let i = 0; i < 8; i++) assert.equal(det.push(0.12, 50, { autoStop: true }).stopReason, null)
  assert.equal(det.heardSpeech(), true)
  assert.equal(det.isSilent(), false)

  // Pause back to ambient noise for 1000ms triggers auto-stop
  let last
  for (let i = 0; i < 20; i++) last = det.push(0.01, 50, { autoStop: true })
  assert.equal(last.stopReason, "silence")
})

test("silence detector identifies hardware mute and no-speech timeout", () => {
  const det = createSilenceDetector({ noSpeechMs: 600, maxMs: 5000 })
  let last
  for (let i = 0; i < 12; i++) last = det.push(0.0005, 50, { autoStop: true })
  assert.equal(last.stopReason, "no_speech")
  assert.equal(det.isSilent(), true)

  // PTT mode does not auto-stop on no_speech, only hits maxMs, and still flags muted mic
  const ptt = createSilenceDetector({ noSpeechMs: 200, maxMs: 500 })
  for (let i = 0; i < 9; i++) assert.equal(ptt.push(0.0002, 50, { autoStop: false }).stopReason, null)
  assert.equal(ptt.push(0.0002, 50, { autoStop: false }).stopReason, "max_duration")
  assert.equal(ptt.isSilent(), true)
  assert.equal(new SilentAudioError().code, "SILENT_AUDIO")
})

test("computeRms handles silence and known wave", () => {
  assert.equal(computeRms(new Float32Array(0)), 0)
  assert.ok(Math.abs(computeRms(new Float32Array([0.5, -0.5, 0.5, -0.5])) - 0.5) < 1e-6)
})

function fakeAudioEnv(t) {
  const savedCtx = Object.getOwnPropertyDescriptor(globalThis, "AudioContext")
  t.after(() => {
    if (savedCtx) Object.defineProperty(globalThis, "AudioContext", savedCtx)
    else delete globalThis.AudioContext
  })
  const state = { closed: 0, stopped: 0, feed: null }
  class FakeAudioContext {
    constructor() {
      this.sampleRate = 16000
      this.state = "running"
      this.destination = {}
    }
    createGain() { return { gain: { value: 1 }, connect() {}, disconnect() {} } }
    createMediaStreamSource() { return { connect() {}, disconnect() {} } }
    createScriptProcessor() {
      const node = {
        onaudioprocess: null,
        connect() {},
        disconnect() {}
      }
      state.feed = arr => node.onaudioprocess?.({ inputBuffer: { getChannelData: () => arr } })
      return node
    }
    close() {
      state.closed++
      return Promise.resolve()
    }
  }
  globalThis.AudioContext = FakeAudioContext
  const devices = {
    getUserMedia: async () => ({
      getTracks: () => [{ stop() { state.stopped++ } }]
    })
  }
  return { state, devices }
}

test("captureSpeech records 16kHz WAV, auto-stops on silence, and cleans up resources", async t => {
  const { state, devices } = fakeAudioEnv(t)
  const signal = new AbortController()
  const stop = new AbortController()
  const levels = []
  const pending = captureSpeech({
    signal: signal.signal,
    stopSignal: stop.signal,
    isAutoStop: () => true,
    onLevel: v => levels.push(v),
    devices
  })
  await new Promise(r => setImmediate(r))
  // 200ms speech (16000Hz -> 1600 samples = 100ms)
  const speech = new Float32Array(1600)
  for (let i = 0; i < speech.length; i++) speech[i] = Math.sin(i * 0.2) * 0.25
  for (let i = 0; i < 4; i++) state.feed(speech)
  // 1500ms silence -> triggers VAD stop (1400ms)
  const quiet = new Float32Array(1600)
  for (let i = 0; i < 16; i++) state.feed(quiet)

  const res = await pending
  assert.equal(res.type, "audio/wav")
  const raw = new Uint8Array(await res.blob.arrayBuffer())
  assert.equal(Buffer.from(raw.subarray(0, 4)).toString("ascii"), "RIFF")
  assert.equal(Buffer.from(raw.subarray(8, 12)).toString("ascii"), "WAVE")
  assert.ok(levels.some(v => v > 0.2))
  assert.equal(levels.at(-1), 0)
  assert.equal(state.stopped, 1)
  assert.equal(state.closed, 1)
})

test("captureSpeech rejects muted microphone with SilentAudioError and releases track", async t => {
  const { state, devices } = fakeAudioEnv(t)
  const signal = new AbortController()
  const stop = new AbortController()
  const pending = captureSpeech({
    signal: signal.signal,
    stopSignal: stop.signal,
    isAutoStop: () => false,
    devices
  })
  await new Promise(r => setImmediate(r))
  state.feed(new Float32Array(1600))
  stop.abort()
  await assert.rejects(pending, { code: "SILENT_AUDIO" })
  assert.equal(state.stopped, 1)
  assert.equal(state.closed, 1)
})

test("captureSpeech aborts cleanly while suspended AudioContext.resume() hangs", async t => {
  const { state, devices } = fakeAudioEnv(t)
  const signal = new AbortController()
  const stop = new AbortController()
  const hangingCtx = {
    sampleRate: 16000,
    state: "suspended",
    resume: () => new Promise(() => {}),
    close: () => {
      state.closed++
      return Promise.resolve()
    }
  }
  const pending = captureSpeech({
    signal: signal.signal,
    stopSignal: stop.signal,
    audioCtx: hangingCtx,
    devices
  })
  await new Promise(r => setImmediate(r))
  signal.abort()
  await assert.rejects(pending, { name: "AbortError" })
  assert.equal(state.stopped, 1)
  assert.equal(state.closed, 1)
})

test("immediate speech survives calibration without treating steady fan noise as an utterance", () => {
  for (const delay of [0, 300]) {
    const detector = createSilenceDetector()
    for (let t = 0; t < delay; t += 10) detector.push(0.001, 10)
    for (let t = 0; t < 1000; t += 10) detector.push(0.04, 10)
    let result
    for (let t = 0; t < 1400; t += 10) result = detector.push(0.001, 10)
    assert.equal(result.stopReason, "silence")
    assert.equal(result.heardSpeech, true)
  }
  const fan = createSilenceDetector()
  for (let i = 0; i < 600; i++) fan.push(0.02, 10)
  assert.equal(fan.heardSpeech(), false)
})

for (const phase of ["permission", "resume", "worklet"]) {
  test(`release or time limit interrupts pending ${phase} and frees the microphone`, { timeout: 1500 }, async t => {
    const { state, devices } = fakeAudioEnv(t)
    const stop = new AbortController()
    const deferred = Promise.withResolvers()
    const ctx = new AudioContext()
    if (phase === "permission") devices.getUserMedia = () => deferred.promise
    if (phase === "resume") {
      ctx.state = "suspended"
      ctx.resume = () => deferred.promise
    }
    if (phase === "worklet") ctx.audioWorklet = { addModule: () => deferred.promise }
    let ready = false
    const pending = captureSpeech({
      signal: new AbortController().signal, stopSignal: stop.signal, devices, audioCtx: ctx,
      onReady: () => { ready = true }
    })
    await new Promise(r => setImmediate(r))
    stop.abort()
    await assert.rejects(pending, { name: "AbortError" })
    assert.equal(state.closed, 1)
    assert.equal(state.stopped, phase === "permission" ? 0 : 1)
    deferred.resolve({ getTracks: () => [{ stop() { state.stopped++ } }] })
    await new Promise(r => setImmediate(r))
    assert.equal(state.stopped, 1)
    assert.equal(ready, false)
    assert.equal(state.feed, null)
  })
}
