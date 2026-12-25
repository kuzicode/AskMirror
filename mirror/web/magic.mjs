// Cut at punctuation when possible. Keep decimal points and punctuation with
// their neighbours. Text bounds are conservative for the largest kiosk type.
export function pages(text, limit = 30) {
  const chars = Array.from(text), result = []
  const punct = /[，、。？！；：,.!?:;]/
  while (chars.length > limit) {
    let cut
    for (let i = limit - 1; i >= Math.floor(limit * .54); i--) {
      if (!punct.test(chars[i]) || (chars[i] === "." && /[a-z0-9]/i.test(chars[i + 1]))) continue
      cut ??= i + 1
      if (/[。！？.!?]/.test(chars[i])) {
        cut = i + 1
        break
      }
    }
    cut ??= limit
    if (punct.test(chars[cut])) cut++
    result.push(chars.splice(0, cut).join(""))
  }
  if (chars.length) result.push(chars.join(""))
  return result
}

export function pager(reply, dots) {
  let clock
  return (text, rotate = false) => {
    clearInterval(clock)
    const list = rotate ? pages(text, innerHeight <= 640 ? 20 : 30) : [text]
    let i = 0
    dots.replaceChildren()
    reply.textContent = list[0] || ""
    if (list.length < 2) return
    for (const _ of list) dots.append(document.createElement("span"))
    dots.children[0].className = "current"
    clock = setInterval(() => {
      i = (i + 1) % list.length
      reply.textContent = list[i]
      for (const [n, dot] of Array.from(dots.children).entries()) dot.classList.toggle("current", n === i)
      if (!matchMedia("(prefers-reduced-motion: reduce)").matches) {
        reply.animate([{ opacity: .4, transform: "translateY(5px)" }, { opacity: 1, transform: "none" }], { duration: 290 })
      }
    }, 4100)
  }
}

// A small transparent layer, independent of devicePixelRatio. Nothing runs in
// standby. Draw the first frame synchronously and skip frames on slow devices.
export function veil(canvas) {
  const ctx = canvas.getContext("2d")
  if (!ctx) return () => {}
  const reduced = matchMedia("(prefers-reduced-motion: reduce)")
  const drops = Array.from({ length: 60 }, (_, i) => ({
    x: ((i * 37) % 61 + .5) / 61,
    y: (i * .618) % 1, v: .16 + i % 9 * .024, size: .04 + i % 6 * .026
  }))
  let timer, stage, start
  function frame() {
    const w = canvas.width, h = canvas.height
    const elapsed = (performance.now() - start) / 1000
    const thinking = stage === "thinking" || stage === "transcribing"
    ctx.clearRect(0, 0, w, h)
    const colour = thinking ? "165,161,255" : "112,236,223"
    for (const [i, d] of drops.entries()) {
      const x = d.x * w + Math.sin(elapsed * 1.5 + d.y * 20) * 2
      const edge = Math.pow(Math.abs(d.x - .5) * 2, 1.8)
      const y = ((d.y + elapsed * d.v * (thinking ? 1.28 : .82)) % 1.3) * h
      const length = d.size * h
      const shade = i % 4 ? colour : "178,224,255"
      const alpha = (.055 + edge * .37) * (stage === "speech" ? .6 : 1)
      const streak = ctx.createLinearGradient(0, y - length, 0, y)
      streak.addColorStop(0, "transparent")
      streak.addColorStop(1, "rgba(" + shade + "," + alpha + ")")
      ctx.fillStyle = streak
      ctx.fillRect(x, y - length, i % 5 ? .58 : 1.2, length)
      if (i % 3 === 0) {
        ctx.fillStyle = "rgba(" + shade + "," + Math.min(1, alpha * 2.8) + ")"
        ctx.fillRect(x - .55, y, 1.5, 1.4)
      }
    }
  }
  return next => {
    clearInterval(timer)
    canvas.hidden = !["wake", "speech", "thinking", "transcribing", "listening"].includes(next)
    if (canvas.hidden) return
    stage = next
    start = performance.now()
    const scale = Math.min(320 / Math.max(innerWidth, innerHeight), 1)
    canvas.width = Math.round(innerWidth * scale)
    canvas.height = Math.round(innerHeight * scale)
    frame()
    if (!reduced.matches) timer = setInterval(frame, 80)
  }
}

// Subtle process line beneath the centered reply: shows live hearing text or
// gentle thinking/working milestones without leaking internal tool details.
export function processFeed(container) {
  if (!container) return { clear() {}, hearing() {}, start() {}, step() {} }
  let past = "", now = "", showTip = false, tipTimer = null

  function paint() {
    container.replaceChildren()
    if (!past && !now && !showTip) {
      container.hidden = true
      return
    }
    container.hidden = false
    if (past) {
      const p = document.createElement("div")
      p.className = "proc-past"
      p.textContent = "✓ " + past
      container.append(p)
    }
    if (now) {
      const n = document.createElement("div")
      n.className = "proc-now"
      n.textContent = now
      container.append(n)
    }
    if (showTip) {
      const tip = document.createElement("div")
      tip.className = "proc-tip"
      tip.textContent = "想停下，直接叫我停下"
      container.append(tip)
    }
  }

  return {
    clear() {
      clearTimeout(tipTimer)
      tipTimer = null
      past = now = ""
      showTip = false
      paint()
    },
    hearing(text) {
      clearTimeout(tipTimer)
      tipTimer = null
      past = ""
      showTip = false
      now = text ? `「${text}」` : ""
      paint()
    },
    start({ office = false } = {}) {
      clearTimeout(tipTimer)
      tipTimer = null
      past = ""
      now = ""
      showTip = false
      if (office) {
        tipTimer = setTimeout(() => {
          showTip = true
          paint()
        }, 2600)
      }
      paint()
    },
    step(text, done = false) {
      if (!text) return
      if (done) {
        if (now && !now.startsWith("「")) past = now.replace(/^·\s*/, "")
        now = "· " + text
      } else {
        if (now && now !== "· " + text && !now.startsWith("「")) past = now.replace(/^·\s*/, "")
        now = "· " + text
      }
      paint()
    }
  }
}
