// One display, one in-memory conversation. A later utterance invalidates
// any unfinished reply, even when a transport ignores AbortSignal.
export function conversation({ render, ask, local, office = false }) {
  let active = false, speaking = false, pending
  const history = []
  function cancel() {
    pending?.abort()
    pending = null
  }
  function exit() {
    active = speaking = false
    cancel()
    history.length = 0
    render("idle")
  }
  async function question(text) {
    cancel()
    speaking = false
    const result = local(text)
    if (result) return render("answer", result)
    const task = new AbortController()
    pending = task
    render("thinking")
    const timeout = setTimeout(() => task.abort(), office ? 310000 : 30000)
    try {
      const reply = await ask({ text, history: history.slice() }, task.signal, partial => {
        if (pending === task && !speaking) render("partial", partial)
      }, (message, kind = "thinking") => {
        if (pending === task && !speaking) render(kind, message)
      })
      if (pending !== task || !active) return
      history.push({ question: text, answer: reply })
      if (history.length > 4) history.shift()
      if (!speaking) render("answer", reply)
    } catch {
      if (pending === task && !speaking) render("answer", office ? "信号晃了一下，事情还在慢慢办着。" : "刚才没接上，再问我一次吧")
    } finally {
      clearTimeout(timeout)
      if (pending === task) pending = null
    }
  }
  function event({ state, text }) {
    if (state === "exit") return exit()
    if (state === "wake") {
      active = true
      speaking = false
      return render("wake")
    }
    if (!active) return
    if (state === "speech") {
      speaking = true
      render("speech")
    }
    if (state === "hearing" && text) {
      speaking = true
      render("hearing", text)
    }
    if (state === "question" && text) return question(text)
  }
  return { event, exit, get active() { return active } }
}

async function events(path, id, body, signal, receive) {
  const response = await fetch("/api/" + path, {
    method: "POST", signal, cache: "no-store", redirect: "error",
    headers: { "Content-Type": "application/json", "X-AskMirror": "1", "X-AskMirror-Display": id },
    body
  })
  if (!response.ok) throw new Error("连接不可用")
  const reader = response.body.pipeThrough(new TextDecoderStream()).getReader()
  let buffer = ""
  try {
    while (true) {
      const { value, done } = await reader.read()
      if (done) break
      signal.throwIfAborted()
      const lines = (buffer + value).split("\n")
      buffer = lines.pop()
      for (const line of lines) {
        if (line) receive(JSON.parse(line))
      }
    }
  } finally {
    await reader.cancel().catch(() => {})
    reader.releaseLock()
  }
}

export function startDialogue({ id, render, local, indicator, office = false }) {
  async function ask(query, signal, partial, progress) {
    let answer
    await events("dialogue", id, JSON.stringify(query), signal, event => {
      if (event.state === "working") progress(event.text, "thinking")
      if (event.state === "step" || event.state === "step_done") progress(event.text, event.state)
      if (event.state === "partial") partial(event.text)
      if (event.state === "answer") answer = event.text
    })
    if (!answer) throw new Error("未收到完整回答")
    return answer
  }
  const dialog = conversation({ render, local, ask, office })
  let controller, retry, paused = true
  async function connect() {
    if (paused || document.hidden || controller) return
    const task = new AbortController()
    controller = task
    indicator("等我睁开眼睛")
    // A cold Pi loads both speech models before the first heartbeat.
    let deadline = setTimeout(() => task.abort(), 30000)
    const heartbeat = () => {
      clearTimeout(deadline)
      deadline = setTimeout(() => task.abort(), 12000)
    }
    try {
      await events("listen", id, "", task.signal, event => {
        if (controller !== task) return
        heartbeat()
        if (event.state === "ready" || event.state === "exit") indicator("我在等候你的一声「魔镜」")
        dialog.event(event)
      })
    } catch { /* reconnect on device loss */ }
    finally {
      task.abort()
      clearTimeout(deadline)
      if (controller === task) {
        controller = null
        if (dialog.active) dialog.exit()
        indicator("我暂时听不见你，请看看麦克风")
        retry = setTimeout(connect, 5000)
      }
    }
  }
  function pause() {
    paused = true
    clearTimeout(retry)
    controller?.abort()
    controller = null
    if (dialog.active) dialog.exit()
    indicator("我先安静一会儿，按 V 再唤我")
  }
  function resume() {
    paused = false
    connect()
  }
  resume()
  return { pause, resume, get active() { return dialog.active } }
}
