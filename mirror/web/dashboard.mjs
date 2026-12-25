import { formatPrice, formatChange } from "./greetings.mjs"

const SVG_NS = "http://www.w3.org/2000/svg"
const MAX_MARKET_ROWS = 8

const ICON_PATHS = {
  sun: [
    ["circle", { cx: "12", cy: "12", r: "4" }],
    ["path", { d: "M12 2v2m0 16v2M4.93 4.93l1.41 1.41m11.32 11.32 1.41 1.41M2 12h2m16 0h2M4.93 19.07l1.41-1.41m11.32-11.32 1.41-1.41" }]
  ],
  partly: [
    ["path", { d: "M12 3v1.5M5.6 5.6l1.1 1.1M3 12h1.5m4.2-3.5a4 4 0 0 1 6.7 1.3" }],
    ["path", { d: "M8 18h9a3.5 3.5 0 0 0 .4-7 5 5 0 0 0-9.6 1.5A3 3 0 0 0 8 18z" }]
  ],
  cloud: [
    ["path", { d: "M7 18h10a4 4 0 0 0 .6-7.9A5.5 5.5 0 0 0 6.8 11 3.5 3.5 0 0 0 7 18z" }]
  ],
  fog: [
    ["path", { d: "M6 12h12a3.5 3.5 0 0 0 .2-7 5 5 0 0 0-9.6 1.2A3 3 0 0 0 6 12z" }],
    ["path", { d: "M4 16h16M6 20h12" }]
  ],
  rain: [
    ["path", { d: "M7 14h10a3.5 3.5 0 0 0 .5-7A5 5 0 0 0 7.7 8.4 3 3 0 0 0 7 14z" }],
    ["path", { d: "M9 17.5 8 21m4-3.5-1 3.5m4-3.5-1 3.5" }]
  ],
  snow: [
    ["path", { d: "M7 14h10a3.5 3.5 0 0 0 .5-7A5 5 0 0 0 7.7 8.4 3 3 0 0 0 7 14z" }],
    ["path", { d: "M9 18h.01M12 19h.01M15 18h.01" }]
  ],
  storm: [
    ["path", { d: "M7 14h10a3.5 3.5 0 0 0 .5-7A5 5 0 0 0 7.7 8.4 3 3 0 0 0 7 14z" }],
    ["path", { d: "m12.5 14-2 4h3l-1.5 3.5" }]
  ]
}

function makeWeatherSVG(kind) {
  const svg = document.createElementNS(SVG_NS, "svg")
  svg.setAttribute("viewBox", "0 0 24 24")
  svg.setAttribute("aria-hidden", "true")
  const shapes = ICON_PATHS[kind] || ICON_PATHS.cloud
  for (const [tag, attrs] of shapes) {
    const el = document.createElementNS(SVG_NS, tag)
    for (const [k, v] of Object.entries(attrs)) el.setAttribute(k, v)
    svg.appendChild(el)
  }
  return svg
}

function renderMarket(panel, list, quotes) {
  const items = Array.isArray(quotes) ? quotes.slice(0, MAX_MARKET_ROWS) : []
  panel.hidden = items.length === 0
  if (panel.hidden) return
  list.replaceChildren()
  for (const q of items) {
    const li = document.createElement("li")
    li.className = "mkt-row"
    if (q.stale) li.dataset.stale = "1"
    const label = document.createElement("span")
    label.className = "mkt-name"
    label.textContent = q.label || q.id
    if (q.marketState === "closed") li.title = "常规休市时段"
    const price = document.createElement("span")
    price.className = "mkt-price"
    price.textContent = formatPrice(q.price, q.unit || "")
    const chg = document.createElement("span")
    const dir = q.direction === "up" || q.direction === "down" ? q.direction : "flat"
    chg.className = `mkt-chg ${dir}`
    chg.textContent = formatChange(q.changePct, dir)
    li.append(label, price, chg)
    list.appendChild(li)
  }
}

function renderWeather(panel, weather) {
  panel.hidden = !weather
  if (!weather) return
  const iconBox = panel.querySelector("#weather-icon")
  iconBox.replaceChildren(makeWeatherSVG(weather.icon))
  panel.querySelector("#weather-temp").textContent = `${Math.round(weather.temp)}°`
  panel.querySelector("#weather-name").textContent = weather.name || ""
  const subParts = [weather.description, `体感 ${Math.round(weather.apparent)}°`]
  if (weather.humidity > 0) subParts.push(`湿度 ${weather.humidity}%`)
  panel.querySelector("#weather-sub").textContent = subParts.filter(Boolean).join(" · ")
  const dailyEl = panel.querySelector("#weather-daily")
  dailyEl.replaceChildren()
  for (const d of (weather.daily || []).slice(0, 3)) {
    const li = document.createElement("li")
    li.className = "w-day"
    const lbl = document.createElement("span")
    lbl.className = "w-day-lbl"
    lbl.textContent = d.label
    const icon = document.createElement("span")
    icon.className = "w-day-ico"
    icon.appendChild(makeWeatherSVG(d.icon))
    const range = document.createElement("span")
    range.className = "w-day-rng"
    range.textContent = `${Math.round(d.min)}° / ${Math.round(d.max)}°`
    li.append(lbl, icon, range)
    dailyEl.appendChild(li)
  }
}

export function dataNote(rows, demo, offline) {
  const stale = rows.filter(row => offline || row.stale)
  const tags = demo ? ["演示"] : []
  if (stale.length) {
    tags.push(offline ? "已断连" : stale.length === rows.length ? "未更新" : "部分未更新")
    const times = stale.map(row => Date.parse(row.updatedAt)).filter(Number.isFinite)
    if (times.length && !demo) {
      const last = new Date(Math.min(...times))
      const date = last.toDateString() === new Date().toDateString() ? "" : `${last.getMonth() + 1}/${last.getDate()} `
      tags.push(date + last.toTimeString().slice(0, 5))
    }
  }
  return tags.join(" · ")
}

function showStatus(panel, id, rows, demo, offline) {
  panel.toggleAttribute("data-stale", offline || rows.some(row => row.stale))
  document.getElementById(id).textContent = dataNote(rows, demo, offline)
}

export function startDashboard({ onWeather, intervalMs = 60000 } = {}) {
  const marketPanel = document.getElementById("market-panel")
  const marketList = document.getElementById("market-list")
  const weatherPanel = document.getElementById("weather-panel")
  let last
  async function pull() {
    let offline = false
    try {
      const res = await fetch("/api/dashboard", { signal: AbortSignal.timeout(8000) })
      if (!res.ok) throw new Error("dashboard unavailable")
      const data = await res.json()
      if (!Array.isArray(data.market) || typeof data.demo !== "boolean") throw new Error("invalid snapshot")
      renderMarket(marketPanel, marketList, data.market)
      renderWeather(weatherPanel, data.weather)
      last = data
    } catch {
      offline = true
    }
    if (!last) return
    const { market, weather, demo } = last
    showStatus(marketPanel, "market-note", market, demo, offline)
    showStatus(weatherPanel, "weather-note", weather ? [weather] : [], demo, offline)
    onWeather?.(offline || demo || weather?.stale ? "" : weather?.condition || "")
  }

  pull()
  return setInterval(pull, intervalMs)
}
