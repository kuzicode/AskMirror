const NUM = "\\d{1,4}|[一二两三四五六七八九]?十[一二三四五六七八九]?|[一二两三四五六七八九]"

function number(value) {
  if (/^\d+$/.test(value)) return Number(value)
  const units = "零一二三四五六七八九"
  const [a, b] = value.replace("两", "二").split("十")
  if (b === undefined) return units.indexOf(a)
  return (a ? units.indexOf(a) : 1) * 10 + units.indexOf(b)
}

function parseDuration(expr) {
  if (expr === "半分钟") return 30
  const decimal = expr.match(/^(\d{1,4})[.点](\d{1,3})(分钟?|秒钟?)$/)
  if (decimal) {
    const scale = 10 ** decimal[2].length
    const units = Number(decimal[1]) * scale + Number(decimal[2])
    return units * (decimal[3].startsWith("分") ? 60 : 1) / scale
  }
  let m = expr.match(new RegExp(`^(${NUM})分钟?半$`))
  if (m) return number(m[1]) * 60 + 30
  m = expr.match(new RegExp(`^(${NUM})分钟?(${NUM})秒钟?$`))
  if (m) return number(m[1]) * 60 + number(m[2])
  m = expr.match(new RegExp(`^(${NUM})(分钟|分|秒钟|秒)$`))
  if (m) return number(m[1]) * (m[2].startsWith("分") ? 60 : 1)
  return null
}

export function timerCommand(text) {
  if (/[?？]/.test(text)) return null
  const command = text.replace(/\s/g, "").replace(/(?<!\d)[，,。！!]|[，,。！!.](?!\d)/g, "")
  if (/^(?:帮我)?(?:取消|停止)(?:倒?计时|计时器)$/.test(command)) return { stop: true }
  const lead = command.match(/^(?:帮我)?(?:设置|定(?:一个|个)?)?倒?计时(.+)$/)
  const tail = !lead && command.match(/^(?:帮我)?(?:设置|定(?:一个|个)?)?(.+?)(?:的)?倒?计时$/)
  const expr = lead?.[1] || tail?.[1]
  if (!expr) return null
  const seconds = parseDuration(expr)
  if (seconds === null) return /^[\d.点，,。]+(?:分钟?|秒钟?)$/.test(expr) ? { invalid: true } : null
  return Number.isInteger(seconds) && seconds >= 1 && seconds <= 3600 ? { seconds } : { invalid: true }
}

export function countdown(seconds) {
  return [Math.floor(seconds / 60), seconds % 60].map(n => String(n).padStart(2, "0")).join(":")
}
