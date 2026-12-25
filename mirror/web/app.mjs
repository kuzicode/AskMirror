import { photo, localVoice, speak } from "./media.mjs"
import { captureSpeech, SilentAudioError } from "./audio.mjs"
import { timerCommand, countdown } from "./timer.mjs"
import { pickGreeting, clampReplyText } from "./greetings.mjs"
import { startDashboard } from "./dashboard.mjs"
import { startDialogue } from "./dialogue.mjs"
import { pager, veil, processFeed } from "./magic.mjs"

const $ = id => document.getElementById(id)
const showPage = pager($("reply"), $("pages"))
const animateVeil = veil($("veil"))
const processNotes = processFeed($("process"))
const displayID = new URLSearchParams(location.hash.slice(1)).get("display")
if (displayID) history.replaceState(null, "", location.pathname + location.search)
let handsFree, muted = false
const GREETING_INTERVAL_MS = 30000
const IDLE_RESET_MS = 50000
const FADE_MS = 550
const TAP_THRESHOLD_MS = 350

let mode, job, voiceSession, reset, fadeTimer
let image = "", until = 0, voice = false, suppressPointerUp = false
let idle = true, currentGreeting = "", weatherCondition = "", lastLevelAt = 0

const reducedMotion = () => globalThis.matchMedia?.("(prefers-reduced-motion: reduce)")?.matches

function setKiosk(enabled) {
  document.body.toggleAttribute("data-kiosk", !!enabled)
}

function setStage(stage) {
  animateVeil(stage)
  document.body.dataset.state = stage
  if (stage !== "listening") document.body.style.setProperty("--level", "0")
}

function setLevel(level) {
  const now = Date.now()
  if (level > 0 && now - lastLevelAt < 45) return
  lastLevelAt = now
  document.body.style.setProperty("--level", Math.max(0, Math.min(1, level)).toFixed(3))
}

function setReplyText(message, hint = "", isGreeting = false) {
  clearTimeout(fadeTimer)
  const el = $("reply")
  el.classList.remove("fading")
  const text = isGreeting ? message : clampReplyText(message)
  showPage(text, !isGreeting && !hint)
  el.classList.toggle("compact", !isGreeting && Array.from(text).length > 32)
  $("hint").textContent = hint
}

function display(message, hint = "") {
  idle = false
  setReplyText(message, hint, false)
}

function showGreeting(animate = false) {
  idle = true
  document.body.removeAttribute("data-result")
  const next = pickGreeting({ weatherCondition, previous: currentGreeting, mirror: document.body.hasAttribute("data-kiosk") })
  currentGreeting = next
  if (!animate || reducedMotion()) {
    setReplyText(next, "", true)
    return
  }
  const el = $("reply")
  clearTimeout(fadeTimer)
  el.classList.add("fading")
  fadeTimer = setTimeout(() => {
    if (!idle) return
    showPage(next)
    el.classList.remove("compact", "fading")
    $("hint").textContent = ""
  }, FADE_MS)
}

const dateFmt = new Intl.DateTimeFormat("zh-CN", { month: "long", day: "numeric" })
const weekdayFmt = new Intl.DateTimeFormat("zh-CN", { weekday: "long" })
function tick() {
  const now = new Date()
  const time = now.toTimeString()
  $("hm").textContent = time.slice(0, 5)
  $("seconds").textContent = time.slice(6, 8)
  $("date").textContent = dateFmt.format(now) + "　" + weekdayFmt.format(now)
  if (!until) return
  const left = Math.ceil((until - Date.now()) / 1000)
  $("remaining").textContent = left > 0 ? countdown(left) : "时间到了"
  if (left <= 0) {
    until = 0
    if (voice && !job) speak("时间到了", noVoice)
  }
}
tick()
setInterval(tick, 1000)

function timer(command) {
  if (command.invalid) return "我可以帮你计时一秒到一小时"
  if (!command.stop && until) return "我还在计时，先说「取消计时」吧"
  $("timer").hidden = !!command.stop
  until = command.stop ? 0 : Date.now() + command.seconds * 1000
  tick()
  return command.stop ? "好，不计时了" : "我替你看着时间"
}

function noVoice() {
  setVoice(false)
  $("hint").textContent = "未找到可用的本地中文声线，使用字幕"
}

function setVoice(enabled) {
  voice = enabled
  $("audio").setAttribute("aria-pressed", String(voice))
  $("audio").textContent = voice ? "朗读开" : "朗读关"
  if (!voice) globalThis.speechSynthesis?.cancel()
}

function refresh() {
  const listening = !!voiceSession
  document.body.toggleAttribute("data-busy", !!job)
  $("cancel").hidden = !job && !image && $("form").hidden
  $("camera").disabled = !!job || !mode
  $("keyboard").disabled = !!job
  $("talk").disabled = !mode?.voice || (!!job && !listening)
  $("talk").classList.toggle("active", listening)
  $("send").disabled = !!job
  $("text").disabled = !!job
}

function attach(value) {
  image = value
  $("preview").hidden = !image
  $("scene").toggleAttribute("hidden", image !== "demo")
  $("shot").hidden = !image || image === "demo"
  if ($("shot").hidden) $("shot").removeAttribute("src")
  else $("shot").src = image
}

function clear() {
  clearTimeout(reset)
  const pending = job
  job = voiceSession = null
  pending?.abort()
  globalThis.speechSynthesis?.cancel()
  setStage("idle")
  $("form").hidden = true
  $("text").value = ""
  attach("")
  showGreeting(true)
  refresh()
  if (!muted && !document.hidden && !handsFree?.active) handsFree?.resume()
}

function armReset() {
  clearTimeout(reset)
  reset = setTimeout(clear, IDLE_RESET_MS)
}

async function run(label, action, seconds = 50, stage = "thinking") {
  if (job) return
  handsFree?.pause()
  clearTimeout(reset)
  globalThis.speechSynthesis?.cancel()
  const task = new AbortController()
  job = task
  const limit = setTimeout(() => task.abort(), seconds * 1000)
  task.signal.onabort = () => {
    if (job !== task) return
    job = voiceSession = null
    setStage("idle")
    display("刚才走神没接上", "请看看网络和设备是否连好")
    refresh()
    armReset()
  }
  setStage(stage)
  display(label)
  refresh()
  try {
    await action(task.signal)
  } catch (e) {
    if (job !== task) return
    if (e instanceof SilentAudioError || e?.code === "SILENT_AUDIO") display("我没听清", "请靠近一点，或看看麦克风有没有静音")
    else if (e.name === "AbortError") display("录音已取消", "按住或轻按空格即可重新说话")
    else if (e instanceof DOMException) display("我没能连上设备", "请检查连接和权限")
    else display("这次没接上", e.message)
  } finally {
    clearTimeout(limit)
    if (job === task) {
      job = voiceSession = null
      setStage("idle")
      refresh()
      armReset()
      if (!muted && !document.hidden && $("form").hidden) handsFree?.resume()
    }
  }
}

async function post(path, data, type, signal) {
  const response = await fetch("/api/" + path, {
    method: "POST", signal, body: data, redirect: "error",
    headers: { "Content-Type": type, "X-AskMirror": "1", ...(displayID ? { "X-AskMirror-Display": displayID } : {}) }
  })
  let reply = {}
  try { reply = await response.json() } catch {}
  signal.throwIfAborted()
  if (!response.ok) throw new Error(reply.error || "请稍后再试")
  if (typeof reply.text !== "string") throw new Error("刚才没听清回信")
  return reply.text
}

async function answer(text, signal) {
  const command = !image && timerCommand(text)
  let result
  if (command) result = timer(command)
  else {
    setStage("thinking")
    display(mode?.demo ? "正在演示" : "让我想一想")
    result = await post("ask", JSON.stringify({ text, image }), "application/json", signal)
  }
  attach("")
  $("text").value = ""
  $("form").hidden = true
  setStage("idle")
  document.body.setAttribute("data-result", "")
  display(result)
  if (voice) speak(result, noVoice)
}

function type() {
  if (job) return
  handsFree?.pause()
  if (!image) display("想问什么？")
  $("form").hidden = false
  $("text").focus()
  refresh()
  armReset()
}

function capture() {
  if (!mode || job) return
  document.activeElement?.blur()
  run(mode.demo ? "正在模拟拍照" : "正在拍照", async signal => {
    const frame = mode.demo ? "demo" : await photo(signal)
    signal.throwIfAborted()
    attach(frame)
    $("form").hidden = false
    display("照片已就绪", "按 Enter 发送，Esc 丢弃")
  }, 12)
}

function startVoice({ initialAuto = false, source = "key" } = {}) {
  if (!mode?.voice || job) return
  const stopCtrl = new AbortController()
  let demoAutoTimer = null
  const session = {
    startedAt: Date.now(),
    autoStop: initialAuto,
    source,
    live: !!mode.demo,
    stopping: false,
    stop() {
      if (this.stopping) return
      this.stopping = true
      stopCtrl.abort()
    },
    enableAuto() {
      if (this.autoStop || this.stopping) return
      this.autoStop = true
      display(mode.demo ? "正在模拟聆听" : "正在听，说完自动发送", "再按空格结束 · Esc 取消")
      if (mode.demo) demoAutoTimer = setTimeout(() => session.stop(), 1100)
    }
  }
  voiceSession = session
  const max = setTimeout(() => session.stop(), 15000)
  const startLabel = mode.demo
    ? (initialAuto ? "正在模拟聆听" : "松开或轻按后模拟计时 30 秒")
    : (initialAuto ? "正在听，说完自动发送" : "正在听，松开或停顿发送")
  run(startLabel, async signal => {
    try {
      let text
      if (mode.demo) {
        if (initialAuto) demoAutoTimer = setTimeout(() => session.stop(), 1100)
        await new Promise(resolve => {
          stopCtrl.signal.onabort = resolve
          signal.addEventListener("abort", resolve, { once: true })
        })
        signal.throwIfAborted()
        text = image ? "这是什么？" : "计时 30 秒"
      } else {
        const audio = await captureSpeech({
          signal, stopSignal: stopCtrl.signal, isAutoStop: () => session.autoStop,
          echoCancellation: voice, onLevel: setLevel, onReady: () => { session.live = true }
        })
        signal.throwIfAborted()
        if (!audio?.blob?.size) throw new SilentAudioError("未检测到声音")
        voiceSession = null
        setStage("transcribing")
        refresh()
        display("让我听清楚些")
        text = await post("transcribe", audio.blob, audio.type, signal)
      }
      if (image) {
        $("text").value = text
        setStage("idle")
        display("照片已就绪", "按 Enter 发送，Esc 丢弃")
      } else await answer(text, signal)
    } finally {
      clearTimeout(max)
      clearTimeout(demoAutoTimer)
      if (voiceSession === session) voiceSession = null
    }
  }, mode.office ? 370 : 110, "listening")
}

function handleVoiceRelease(expectedSource) {
  if (!voiceSession || voiceSession.stopping || voiceSession.autoStop || voiceSession.source !== expectedSource) return
  if (Date.now() - voiceSession.startedAt < TAP_THRESHOLD_MS) voiceSession.enableAuto()
  else voiceSession.stop()
}

$("form").onsubmit = e => {
  e.preventDefault()
  const query = $("text").value.trim() || (image && "请简短描述这张照片。")
  if (query) run("让我想一想", signal => answer(query, signal), mode?.office ? 310 : 50)
}
$("timer").onclick = () => timer({ stop: true })
$("audio").onclick = () => {
  if (!voice && !localVoice()) return noVoice()
  setVoice(!voice)
  if (voice) speak("已开启本地朗读", noVoice)
}
$("camera").onclick = capture
$("keyboard").onclick = type
$("cancel").onclick = clear
$("remove").onclick = clear
$("text").oninput = armReset
$("talk").onpointerdown = e => {
  if (e.button !== 0 || !e.isPrimary) return
  e.preventDefault()
  if (voiceSession?.autoStop) {
    suppressPointerUp = true
    voiceSession.stop()
    return
  }
  if (voiceSession) return
  suppressPointerUp = false
  $("talk").setPointerCapture(e.pointerId)
  startVoice({ initialAuto: false, source: "pointer" })
}
$("talk").onpointerup = () => {
  if (suppressPointerUp) {
    suppressPointerUp = false
    return
  }
  handleVoiceRelease("pointer")
}
$("talk").onpointercancel = () => {
  if (voiceSession?.source === "pointer" && !voiceSession.stopping) clear()
}
$("talk").oncontextmenu = e => e.preventDefault()
document.onkeydown = e => {
  if (e.isComposing || e.altKey || e.ctrlKey || e.metaKey) return
  if (e.key === "Escape") {
    if (handsFree && !job && $("form").hidden) {
      muted = true
      handsFree.pause()
    }
    return clear()
  }
  if (e.target === $("text")) return
  if (e.code === "Space") {
    e.preventDefault()
    if (e.repeat) return
    if (voiceSession?.autoStop) voiceSession.stop()
    else startVoice({ initialAuto: false, source: "key" })
  } else if (!e.repeat && e.code === "KeyV") {
    e.preventDefault()
    if (handsFree && muted) {
      muted = false
      handsFree.resume()
      return
    }
    if (voiceSession) voiceSession.stop()
    else startVoice({ initialAuto: true, source: "key" })
  } else if (e.key === "Enter" && image && e.target === document.body) {
    e.preventDefault()
    $("form").requestSubmit()
  } else if (!e.repeat && e.code === "KeyC") capture()
  else if (e.code === "KeyT") {
    e.preventDefault()
    if (!e.repeat) type()
  } else if (!e.repeat && e.code === "KeyK") {
    setKiosk(!document.body.hasAttribute("data-kiosk"))
  }
}
document.onkeyup = e => {
  if (e.code === "Space") handleVoiceRelease("key")
}
window.onblur = () => { if (voiceSession && !voiceSession.autoStop && voiceSession.live) clear() }
window.onpagehide = () => { clear(); handsFree?.pause() }
document.onvisibilitychange = () => {
  if (document.hidden) { handsFree?.pause(); clear() }
  else if (!muted) handsFree?.resume()
}

function renderDialogue(stage, text) {
  clearTimeout(reset)
  document.body.toggleAttribute("data-dialog", stage !== "idle")
  if (stage === "idle") {
    processNotes.clear()
    setStage("idle")
    showGreeting()
    return
  }
  if (stage === "hearing") {
    if (document.body.dataset.state !== "speech") {
      setStage("speech")
      display("我听着呢")
    }
    processNotes.hearing(text)
    return
  }
  if (stage === "step" || stage === "step_done") {
    processNotes.step(text, stage === "step_done")
    return
  }
  if (stage === "partial" && document.body.dataset.state === "partial") {
    showPage(Array.from(text).slice(0, 30).join(""))
    return
  }
  if (stage !== document.body.dataset.state) setStage(stage)
  $("mic-text").textContent = stage === "answer" ? "我还在听" :
    stage === "thinking" || stage === "partial" ? "你随时可以叫我停下" : ""
  if (stage === "wake") { processNotes.clear(); display("我在") }
  if (stage === "speech") { processNotes.clear(); display("我听着呢") }
  if (stage === "thinking") {
    if (!text) processNotes.start({ office: !!mode?.office })
    else processNotes.step(text)
    display(text || "让我想一想")
  }
  if (stage === "partial") { processNotes.clear(); idle = false; showPage(Array.from(text).slice(0, 30).join("")) }
  if (stage === "answer") { processNotes.clear(); display(text) }
}

setStage("idle")
setKiosk(new URLSearchParams(location.search).get("kiosk") === "1")
showGreeting(false)
setInterval(() => {
  if (idle && !job && !image && $("form").hidden) showGreeting(true)
}, GREETING_INTERVAL_MS)
startDashboard({ onWeather: cond => { weatherCondition = cond } })

refresh()
globalThis.speechSynthesis?.getVoices?.()
try {
  const response = await fetch("/api/mode")
  if (!response.ok) throw new Error("我暂时断了线")
  mode = await response.json()
  $("mode").hidden = !mode.demo
  $("mode").textContent = mode.demo ? "本机演示" : ""
  if (/^[0-9a-f]{64}$/.test(displayID) && !mode.demo) {
    $("microphone").hidden = false
    handsFree = startDialogue({
      id: displayID, render: renderDialogue, office: !!mode.office,
      local(text) {
        const command = timerCommand(text)
        return command && timer(command)
      },
      indicator(message) { $("mic-text").textContent = message }
    })
  }
  if (mode.office && !displayID) { $("mode").hidden = false; $("mode").textContent = "共享问答仅限实机" }
  if (!mode.voice) $("talk").querySelector("small").textContent = "转写未启用"
  refresh()
} catch {
  $("mode").hidden = false
  $("mode").textContent = "我暂时断了线"
  setReplyText(currentGreeting, "", true)
}
