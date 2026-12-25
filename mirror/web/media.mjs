function stop(stream) {
  for (const track of stream.getTracks()) track.stop()
}

export function waitAbortable(ms, signal) {
  signal.throwIfAborted()
  if (ms <= 0) return Promise.resolve()
  return new Promise((resolve, reject) => {
    const onAbort = () => {
      clearTimeout(id)
      reject(signal.reason)
    }
    const id = setTimeout(() => {
      signal.removeEventListener("abort", onAbort)
      resolve()
    }, ms)
    signal.addEventListener("abort", onAbort, { once: true })
  })
}

function waitVideoReady(video, signal) {
  signal.throwIfAborted()
  if (video.readyState >= 2 && video.videoWidth > 0 && video.videoHeight > 0) return Promise.resolve()
  return new Promise((resolve, reject) => {
    const cleanup = () => {
      video.removeEventListener("loadeddata", check)
      video.removeEventListener("resize", check)
      signal.removeEventListener("abort", onAbort)
    }
    const check = () => {
      if (video.videoWidth > 0 && video.videoHeight > 0) {
        cleanup()
        resolve()
      }
    }
    const onAbort = () => {
      cleanup()
      reject(signal.reason)
    }
    video.addEventListener("loadeddata", check)
    video.addEventListener("resize", check)
    signal.addEventListener("abort", onAbort, { once: true })
  })
}

export function raceAbort(promise, signal) {
  signal.throwIfAborted()
  let onAbort
  const aborted = new Promise((_, reject) => {
    onAbort = () => reject(signal.reason)
    signal.addEventListener("abort", onAbort, { once: true })
  })
  return Promise.race([promise, aborted]).finally(() => {
    signal.removeEventListener("abort", onAbort)
  })
}

export async function withStream(constraints, signal, use, devices = navigator.mediaDevices) {
  if (!devices?.getUserMedia) throw new Error("当前浏览器无法访问设备")
  signal.throwIfAborted()
  const request = devices.getUserMedia(constraints)
  let stream
  try {
    stream = await raceAbort(request, signal)
  } catch (err) {
    // getUserMedia itself cannot be aborted. Dispose of any late grant.
    if (signal.aborted) request.then(stop, () => {})
    throw err
  }
  try {
    // A browser permission prompt can resolve after the button has been released.
    signal.throwIfAborted()
    return await use(stream)
  } finally {
    stop(stream)
  }
}

export function record(signal, released) {
  if (!globalThis.MediaRecorder?.isTypeSupported("audio/webm")) {
    throw new Error("此浏览器不支持 WebM 录音，请打字")
  }
  released.throwIfAborted()
  let earlyRelease
  const cancelled = new Promise((_, reject) => {
    earlyRelease = () => reject(released.reason)
    released.addEventListener("abort", earlyRelease, { once: true })
  })
  const capture = withStream({ audio: { echoCancellation: true, noiseSuppression: true } }, signal, stream => {
    released.removeEventListener("abort", earlyRelease)
    released.throwIfAborted()
    return new Promise((resolve, reject) => {
      const recorder = new MediaRecorder(stream, { mimeType: "audio/webm", audioBitsPerSecond: 48000 })
      const chunks = []
      const finish = () => {
        if (recorder.state !== "inactive") recorder.stop()
      }
      recorder.ondataavailable = event => chunks.push(event.data)
      recorder.onerror = event => reject(event.error)
      recorder.onstop = () => {
        if (signal.aborted) reject(signal.reason)
        else resolve(new Blob(chunks, { type: "audio/webm" }))
      }
      signal.addEventListener("abort", finish, { once: true })
      released.addEventListener("abort", finish, { once: true })
      recorder.start()
    })
  })
  return Promise.race([capture, cancelled])
}

export function photo(signal, warmupMs = 400) {
  return withStream({ video: { width: { ideal: 960 }, height: { ideal: 540 } } }, signal, async stream => {
    const video = document.createElement("video")
    video.muted = true
    video.playsInline = true
    video.srcObject = stream
    try {
      const cancelled = new Promise((_, reject) => {
        signal.addEventListener("abort", () => reject(signal.reason), { once: true })
      })
      await Promise.race([video.play(), cancelled])
      await waitVideoReady(video, signal)
      // Give cold-started UVC cameras time to settle auto-exposure behind a two-way mirror.
      await waitAbortable(warmupMs, signal)
      signal.throwIfAborted()
      const canvas = document.createElement("canvas")
      const scale = Math.min(1, 960 / Math.max(video.videoWidth, video.videoHeight))
      canvas.width = Math.floor(video.videoWidth * scale)
      canvas.height = Math.floor(video.videoHeight * scale)
      if (!canvas.width || !canvas.height) throw new Error("摄像头未返回画面")
      canvas.getContext("2d").drawImage(video, 0, 0, canvas.width, canvas.height)
      return canvas.toDataURL("image/jpeg", .78)
    } finally {
      video.srcObject = null
    }
  })
}

export function localVoice() {
  return globalThis.speechSynthesis?.getVoices().find(v =>
    v.localService && /^(zh|cmn)(-|_|$)/i.test(v.lang))
}

export function speak(text, unavailable) {
  const voice = localVoice()
  if (!voice) return unavailable()
  const line = new SpeechSynthesisUtterance(text.slice(0, 280))
  line.voice = voice
  line.lang = voice.lang
  line.onerror = e => {
    if (!["canceled", "interrupted"].includes(e.error)) unavailable()
  }
  speechSynthesis.cancel()
  speechSynthesis.speak(line)
}
