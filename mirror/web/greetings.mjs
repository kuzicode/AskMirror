const GENERAL = [
  "你好呀，今天过得怎么样？",
  "魔镜在，随时问我"
]

const MORNING = [
  "早安，昨晚睡得可好？",
  "今天看起来状态不错",
  "新的一天，顺顺利利"
]

const AFTERNOON = [
  "下午好，记得喝口水",
  "忙碌之余，歇一分钟",
  "你真好看"
]

const NIGHT = [
  "晚上好，今天辛苦了",
  "今晚也要好好休息呢",
  "夜深了，早点睡"
]

const WEATHER_HINT = {
  rain: "外面有雨，出门记得带伞",
  clear: "今天天气不错"
}

export function greetingPool(hour, weatherCondition = "") {
  let slot
  if (hour >= 5 && hour < 12) slot = MORNING
  else if (hour >= 12 && hour < 18) slot = AFTERNOON
  else slot = NIGHT
  const list = [...slot, ...GENERAL]
  if (WEATHER_HINT[weatherCondition]) list.push(WEATHER_HINT[weatherCondition])
  return list
}

function mirrorGreetings(hour, weather) {
  const lines = hour < 5
    ? ["夜深了，早点歇息吧", "愿你今晚有个好梦", "忙完这一阵，早点歇息吧"]
    : hour < 12
      ? ["早安，愿今天顺心", "新的一天，慢慢来", "愿你今天遇见好事"]
      : hour < 18
        ? ["午安，忙得还顺利吗？", "忙里偷闲，喝口水吧", "歇一会儿，再出发"]
        : ["晚上好，辛苦啦", "今天也辛苦了", "愿你今夜卸下一身疲惫"]
  if (weather === "rain") lines.push("若要出门，别忘了带伞")
  if (weather === "clear" && hour >= 7 && hour < 17) lines.push("阳光正好，出去走走吧")
  return lines
}

export function pickGreeting({ hour = new Date().getHours(), weatherCondition = "", previous = "", random = Math.random, mirror = false } = {}) {
  const pool = mirror ? mirrorGreetings(hour, weatherCondition) : greetingPool(hour, weatherCondition)
  const candidates = pool.length > 1 ? pool.filter(item => item !== previous) : pool
  const idx = Math.min(candidates.length - 1, Math.floor(random() * candidates.length))
  return candidates[idx]
}

const fmtInt = new Intl.NumberFormat("en-US", { maximumFractionDigits: 0 })
const fmtDec = new Intl.NumberFormat("en-US", { minimumFractionDigits: 2, maximumFractionDigits: 2 })

export function formatPrice(price, unit = "") {
  if (!Number.isFinite(price)) return "--"
  const formatted = unit === "$" && Math.abs(price) >= 1000 ? fmtInt.format(Math.round(price)) : fmtDec.format(price)
  return unit ? `${unit}${formatted}` : formatted
}

export function formatChange(pct, direction = "flat") {
  if (!Number.isFinite(pct)) return "— --"
  const abs = Math.abs(pct).toFixed(2)
  if (direction === "up") return `▲ ${abs}%`
  if (direction === "down") return `▼ ${abs}%`
  return `— ${abs}%`
}

export function clampReplyText(text, maxRunes = 70) {
  const clean = String(text ?? "").replace(/\s+/g, " ").trim()
  const chars = Array.from(clean)
  let sentences = 0, lastEnd = 0
  for (let i = 0; i < Math.min(chars.length, maxRunes); i++) {
    if (!"。！？.!?；;".includes(chars[i])) continue
    if (chars[i] === "." && /[a-z0-9]/i.test(chars[i + 1] || "")) continue
    if (!i || lastEnd !== i) sentences++
    lastEnd = i + 1
    if (sentences === 3) return chars.slice(0, lastEnd).join("")
  }
  if (chars.length <= maxRunes) return clean
  if (lastEnd) return chars.slice(0, lastEnd).join("")
  return chars.slice(0, maxRunes - 1).join("") + "…"
}
