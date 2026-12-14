import { photo, record, localVoice, speak } from "./media.mjs"
import { timerCommand, countdown } from "./timer.mjs"

const $ = id => document.getElementById(id)
const welcome = "魔镜在听，今天想问点什么？"
let mode, job, release, reset, image = "", until = 0, voice = false

function display(message, hint = "") {
  $("reply").textContent = message
  $("reply").classList.toggle("long", message.length > 32)
  $("reply").scrollTop = 0
  $("hint").textContent = hint
}

const date = new Intl.DateTimeFormat("zh-CN", { month: "long", day: "numeric" })
const weekday = new Intl.DateTimeFormat("zh-CN", { weekday: "long" })
function tick() {
  const now = new Date()
  const time = now.toTimeString()
  $("hm").textContent = time.slice(0, 5)
  $("seconds").textContent = time.slice(6, 8)
  $("date").textContent = date.format(now) + "　" + weekday.format(now)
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
  if (command.invalid) return "请设置 1 秒到 60 分钟的计时"
  if (!command.stop && until) return "已有计时，请先取消计时"
  $("timer").hidden = !!command.stop
  until = command.stop ? 0 : Date.now() + command.seconds * 1000
  tick()
  return command.stop ? "计时已取消" : "开始计时"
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
  document.body.toggleAttribute("data-busy", !!job)
  $("cancel").hidden = !job && !image && $("form").hidden
  $("camera").disabled = !!job || !mode
  $("keyboard").disabled = !!job
  $("talk").disabled = !mode?.voice || (!!job && !release)
  $("talk").classList.toggle("active", !!release)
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
  job = release = null
  pending?.abort()
  globalThis.speechSynthesis?.cancel()
  $("form").hidden = true
  $("text").value = ""
  attach("")
  display(welcome)
  refresh()
}

function armReset() {
  clearTimeout(reset)
  reset = setTimeout(clear, 60000)
}

async function run(label, action, seconds = 50) {
  if (job) return
  clearTimeout(reset)
  globalThis.speechSynthesis?.cancel()
  const task = new AbortController()
  job = task
  const limit = setTimeout(() => task.abort(), seconds * 1000)
  task.signal.onabort = () => {
    if (job !== task) return
    job = release = null
    display("操作已停止", "请检查权限或连接后重试")
    refresh()
    armReset()
  }
  display(label)
  refresh()
  try {
    await action(task.signal)
  } catch (e) {
    if (job !== task) return
    if (e.name === "AbortError") display("录音已取消", "按住时间过短，或授权后请重新按住说话")
    else if (e instanceof DOMException) display("设备不可用", "请检查连接和浏览器权限")
    else display("这次没有完成", e.message)
  } finally {
    clearTimeout(limit)
    if (job === task) {
      job = release = null
      refresh()
      armReset()
    }
  }
}

async function post(path, data, type, signal) {
  const response = await fetch("/api/" + path, {
    method: "POST", signal, body: data,
    headers: { "Content-Type": type, "X-AskMirror": "1" }
  })
  let reply = {}
  try { reply = await response.json() } catch {}
  signal.throwIfAborted()
  if (!response.ok) throw new Error(reply.error || "请稍后再试")
  if (typeof reply.text !== "string") throw new Error("服务端返回格式异常")
  return reply.text
}

async function answer(text, signal) {
  const command = !image && timerCommand(text)
  let result
  if (command) result = timer(command)
  else {
    display(mode?.demo ? "正在演示" : "正在思考")
    result = await post("ask", JSON.stringify({ text, image }), "application/json", signal)
  }
  attach("")
  $("text").value = ""
  $("form").hidden = true
  display(result)
  if (voice) speak(result, noVoice)
}

function type() {
  if (job) return
  if (!image) display("想问什么？")
  $("form").hidden = false
  $("text").focus()
  refresh()
  armReset()
}

function capture() {
  if (!mode || job) return
  document.activeElement.blur()
  run(mode.demo ? "正在模拟拍照" : "正在拍照", async signal => {
    const frame = mode.demo ? "demo" : await photo(signal)
    signal.throwIfAborted()
    attach(frame)
    $("form").hidden = false
    display("照片已就绪", "按 Enter 发送，Esc 丢弃")
  }, 12)
}

function startVoice() {
  if (!mode?.voice || job) return
  const held = new AbortController()
  release = held
  const max = setTimeout(() => held.abort(), 15000)
  run(mode.demo ? "松开后模拟计时 30 秒" : "正在听，松开结束", async signal => {
    try {
      let text
      if (mode.demo) {
        await new Promise(resolve => {
          held.signal.onabort = resolve
          signal.addEventListener("abort", resolve, { once: true })
        })
        signal.throwIfAborted()
        text = image ? "这是什么？" : "计时 30 秒"
      } else {
        const audio = await record(signal, held.signal)
        signal.throwIfAborted()
        if (!audio.size) throw new Error("没有录到声音")
        release = null
        refresh()
        display("正在转写")
        text = await post("transcribe", audio, "audio/webm", signal)
      }
      if (image) {
        $("text").value = text
        display("照片已就绪", "按 Enter 发送，Esc 丢弃")
      } else await answer(text, signal)
    } finally {
      clearTimeout(max)
    }
  }, 110)
}

$("form").onsubmit = e => {
  e.preventDefault()
  const query = $("text").value.trim() || (image && "请简短描述这张照片。")
  if (query) run("正在处理", signal => answer(query, signal))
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
  $("talk").setPointerCapture(e.pointerId)
  startVoice()
}
$("talk").onpointerup = () => release?.abort()
$("talk").onpointercancel = clear
$("talk").oncontextmenu = e => e.preventDefault()
document.onkeydown = e => {
  if (e.isComposing || e.altKey || e.ctrlKey || e.metaKey) return
  if (e.key === "Escape") return clear()
  if (e.target === $("text")) return
  if (e.code === "Space") {
    e.preventDefault()
    if (!e.repeat) startVoice()
  } else if (e.key === "Enter" && image && e.target === document.body) {
    e.preventDefault()
    $("form").requestSubmit()
  } else if (!e.repeat && e.code === "KeyC") capture()
  else if (e.code === "KeyT") {
    e.preventDefault()
    if (!e.repeat) type()
  }
}
document.onkeyup = e => {
  if (e.code === "Space") release?.abort()
}
window.onblur = () => { if (release) clear() }
window.onpagehide = clear
document.onvisibilitychange = () => { if (document.hidden) clear() }

refresh()
globalThis.speechSynthesis?.getVoices?.()
try {
  const response = await fetch("/api/mode")
  if (!response.ok) throw new Error("镜面服务未连接")
  mode = await response.json()
  $("mode").textContent = mode.label || (mode.demo ? "本机演示" : "Hermes 模式")
  if (!mode.voice) $("talk").querySelector("small").textContent = "转写未启用"
  refresh()
} catch (error) {
  $("mode").textContent = "连接中断"
  display(welcome, error.message)
}
