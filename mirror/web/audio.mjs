import { withStream, record, raceAbort } from "./media.mjs"

export const TARGET_SAMPLE_RATE = 16000

export class SilentAudioError extends Error {
  constructor(message = "未检测到声音") {
    super(message)
    this.name = "SilentAudioError"
    this.code = "SILENT_AUDIO"
  }
}

export function computeRms(samples) {
  if (!samples?.length) return 0
  let sum = 0
  for (let i = 0; i < samples.length; i++) sum += samples[i] * samples[i]
  return Math.sqrt(sum / samples.length)
}

export function mergeChunks(chunks) {
  let total = 0
  for (const c of chunks) total += c?.length || 0
  const out = new Float32Array(total)
  let offset = 0
  for (const c of chunks) {
    if (!c?.length) continue
    out.set(c, offset)
    offset += c.length
  }
  return out
}

export function downsampleTo16k(chunks, inputSampleRate) {
  const input = Array.isArray(chunks) ? mergeChunks(chunks) : chunks
  if (!input?.length) return new Float32Array(0)
  if (!inputSampleRate || inputSampleRate === TARGET_SAMPLE_RATE) return input
  const ratio = inputSampleRate / TARGET_SAMPLE_RATE
  const length = Math.max(1, Math.floor(input.length / ratio))
  const out = new Float32Array(length)
  if (ratio > 1) {
    for (let i = 0; i < length; i++) {
      const start = Math.floor(i * ratio)
      const end = Math.min(input.length, Math.max(start + 1, Math.floor((i + 1) * ratio)))
      let acc = 0
      for (let j = start; j < end; j++) acc += input[j]
      out[i] = acc / (end - start)
    }
  } else {
    for (let i = 0; i < length; i++) {
      const pos = i * ratio
      const idx = Math.floor(pos)
      const frac = pos - idx
      const a = input[idx] || 0
      const b = input[Math.min(input.length - 1, idx + 1)] || a
      out[i] = a + (b - a) * frac
    }
  }
  return out
}

export function trimSilence(samples, { sampleRate = TARGET_SAMPLE_RATE, threshold = 0.008, padMs = 250 } = {}) {
  if (!samples?.length) return new Float32Array(0)
  const win = Math.max(1, Math.floor(sampleRate * 0.02))
  let first = -1, last = -1
  for (let i = 0; i < samples.length; i += win) {
    const end = Math.min(samples.length, i + win)
    if (computeRms(samples.subarray(i, end)) >= threshold) {
      if (first === -1) first = i
      last = end
    }
  }
  if (first === -1) return new Float32Array(0)
  const pad = Math.floor((sampleRate * padMs) / 1000)
  return samples.subarray(Math.max(0, first - pad), Math.min(samples.length, last + pad))
}

export function encodeWav16k(samples, sampleRate = TARGET_SAMPLE_RATE) {
  const dataBytes = samples.length * 2
  const buf = new ArrayBuffer(44 + dataBytes)
  const view = new DataView(buf)
  const writeStr = (offset, s) => {
    for (let i = 0; i < s.length; i++) view.setUint8(offset + i, s.charCodeAt(i))
  }
  writeStr(0, "RIFF")
  view.setUint32(4, 36 + dataBytes, true)
  writeStr(8, "WAVE")
  writeStr(12, "fmt ")
  view.setUint32(16, 16, true)
  view.setUint16(20, 1, true)
  view.setUint16(22, 1, true)
  view.setUint32(24, sampleRate, true)
  view.setUint32(28, sampleRate * 2, true)
  view.setUint16(32, 2, true)
  view.setUint16(34, 16, true)
  writeStr(36, "data")
  view.setUint32(40, dataBytes, true)
  for (let i = 0; i < samples.length; i++) {
    const clamped = Math.max(-1, Math.min(1, samples[i]))
    view.setInt16(44 + i * 2, clamped < 0 ? clamped * 0x8000 : clamped * 0x7fff, true)
  }
  return new Uint8Array(buf)
}

export function createSilenceDetector({
  calibrationMs = 250,
  silenceMs = 1400,
  noSpeechMs = 6000,
  maxMs = 15000,
  minVoiceRms = 0.004,
  minThreshold = 0.012,
  maxThreshold = 0.08,
  floorMultiplier = 2.5,
  minSpeechMs = 180
} = {}) {
  let elapsedMs = 0
  let peakRms = 0
  let floorSum = 0
  let floorCount = 0
  let speechMs = 0
  let initialVoiceMs = 0
  let silentAfterSpeechMs = 0
  let heardSpeech = false

  function currentThreshold() {
    const floor = floorCount ? floorSum / floorCount : 0
    return Math.max(minThreshold, Math.min(maxThreshold, floor * floorMultiplier))
  }

  return {
    push(rms, durationMs, { autoStop = true } = {}) {
      elapsedMs += durationMs
      if (rms > peakRms) peakRms = rms
      if (elapsedMs <= calibrationMs) {
        // An early utterance can occupy the entire calibration window. Keep it
        // as a candidate until the level drops, without treating steady fan noise as speech.
        if (rms >= minThreshold) initialVoiceMs += durationMs
        floorSum += Math.min(rms, 0.03)
        floorCount++
      }
      if (!heardSpeech && initialVoiceMs >= minSpeechMs && rms * floorMultiplier < floorSum / floorCount) {
        heardSpeech = true
        floorSum = rms
        floorCount = 1
      }
      const threshold = currentThreshold()
      if (rms >= threshold) {
        speechMs += durationMs
        silentAfterSpeechMs = 0
        if (speechMs >= minSpeechMs) heardSpeech = true
      } else if (heardSpeech) {
        silentAfterSpeechMs += durationMs
      }
      let stopReason = null
      if (elapsedMs >= maxMs) stopReason = "max_duration"
      else if (autoStop && heardSpeech && silentAfterSpeechMs >= silenceMs) stopReason = "silence"
      else if (autoStop && !heardSpeech && elapsedMs >= noSpeechMs) stopReason = "no_speech"
      const level = Math.min(1, rms / Math.max(threshold * 3.5, 0.08))
      return { level, threshold, heardSpeech, silent: peakRms < minVoiceRms, stopReason }
    },
    isSilent: () => peakRms < minVoiceRms,
    threshold: currentThreshold,
    heardSpeech: () => heardSpeech,
    elapsedMs: () => elapsedMs
  }
}

async function attachPcmSink(ctx, source, signal, onFrame) {
  const sink = ctx.createGain()
  sink.gain.value = 0
  sink.connect(ctx.destination)
  if (ctx.audioWorklet?.addModule) {
    try {
      await raceAbort(ctx.audioWorklet.addModule("/pcm-worklet.mjs"), signal)
      signal.throwIfAborted()
      const node = new AudioWorkletNode(ctx, "askmirror-pcm")
      node.port.onmessage = e => onFrame(e.data)
      source.connect(node)
      node.connect(sink)
      return () => {
        node.port.onmessage = null
        source.disconnect()
        node.disconnect()
        sink.disconnect()
      }
    } catch {
      // Fall back to ScriptProcessorNode when AudioWorklet is unavailable.
    }
  }
  signal.throwIfAborted()
  const proc = ctx.createScriptProcessor(2048, 1, 1)
  proc.onaudioprocess = e => onFrame(new Float32Array(e.inputBuffer.getChannelData(0)))
  source.connect(proc)
  proc.connect(sink)
  return () => {
    proc.onaudioprocess = null
    source.disconnect()
    proc.disconnect()
    sink.disconnect()
  }
}

export async function captureSpeech({
  signal,
  stopSignal,
  isAutoStop = () => false,
  audioCtx = null,
  echoCancellation = false,
  onLevel,
  onReady,
  devices
} = {}) {
  const AudioCtor = globalThis.AudioContext || globalThis.webkitAudioContext
  if (!AudioCtor) {
    const blob = await record(signal, stopSignal)
    return { blob, type: "audio/webm" }
  }
  const startup = stopSignal ? AbortSignal.any([signal, stopSignal]) : signal
  const ctx = audioCtx || new AudioCtor()
  const constraints = {
    audio: {
      channelCount: 1,
      echoCancellation: !!echoCancellation,
      noiseSuppression: true,
      autoGainControl: true
    }
  }
  try {
    return await withStream(constraints, startup, async stream => {
      if (ctx.state === "suspended") await raceAbort(ctx.resume(), startup)
      startup.throwIfAborted()
      const chunks = []
      const detector = createSilenceDetector()
      const source = ctx.createMediaStreamSource(stream)
      let done = false
      let stopReason = "manual"
      let detach = null
      let pendingReason = null
      let finish = reason => { pendingReason = reason }

      try {
        detach = await attachPcmSink(ctx, source, startup, frame => {
          if (done || !frame?.length) return
          chunks.push(frame)
          const rms = computeRms(frame)
          const durMs = (frame.length / ctx.sampleRate) * 1000
          const state = detector.push(rms, durMs, { autoStop: isAutoStop() })
          onLevel?.(state.level)
          if (state.stopReason) finish(state.stopReason)
        })
        startup.throwIfAborted()
        onReady?.()

        await new Promise((resolve, reject) => {
          const onCancel = () => finish("canceled", signal.reason)
          const onStop = () => finish("manual")
          finish = (reason, err) => {
            if (done) return
            done = true
            stopReason = reason
            signal.removeEventListener("abort", onCancel)
            stopSignal?.removeEventListener("abort", onStop)
            if (err) reject(err)
            else resolve()
          }
          if (pendingReason) return finish(pendingReason)
          if (stopSignal?.aborted) return finish("manual")
          signal.addEventListener("abort", onCancel, { once: true })
          stopSignal?.addEventListener("abort", onStop, { once: true })
        })
      } finally {
        detach?.()
        onLevel?.(0)
      }

      signal.throwIfAborted()
      if (!chunks.length && stopReason === "manual") {
        throw new DOMException("aborted", "AbortError")
      }
      if (stopReason === "no_speech" || detector.isSilent()) {
        throw new SilentAudioError("未检测到声音")
      }
      const pcm16k = downsampleTo16k(chunks, ctx.sampleRate)
      const trimmed = trimSilence(pcm16k, { threshold: Math.min(0.008, detector.threshold() * 0.65) })
      const finalSamples = trimmed.length >= TARGET_SAMPLE_RATE * 0.15 ? trimmed : pcm16k
      if (!finalSamples.length) throw new SilentAudioError("未检测到声音")
      const wav = encodeWav16k(finalSamples, TARGET_SAMPLE_RATE)
      return { blob: new Blob([wav], { type: "audio/wav" }), type: "audio/wav" }
    }, devices)
  } finally {
    ctx.close?.().catch(() => {})
  }
}
