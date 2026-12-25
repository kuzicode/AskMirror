#!/usr/bin/env node
// Local-only mock servers for Hermes Gateway (:8642) and OpenAI-compatible STT (:8000).
// Strict loopback binding (127.0.0.1); never stores uploaded audio on disk.
import http from "node:http"

const unsafeTools = process.argv.includes("--unsafe-tools")
const hermesPort = Number(process.env.HERMES_PORT || 8642)
const sttPort = Number(process.env.MOCK_STT_PORT || 8000)
const expectedKey = process.env.HERMES_API_KEY || "dev-mock-key"
const mockTranscript = process.env.MOCK_STT_TEXT || "今天出门需要带伞吗？"

function readBody(req, limit = 3 << 20) {
  return new Promise((resolve, reject) => {
    const chunks = []
    let total = 0
    req.on("data", chunk => {
      total += chunk.length
      if (total > limit) {
        req.destroy()
        reject(new Error("body too large"))
        return
      }
      chunks.push(chunk)
    })
    req.on("end", () => resolve(Buffer.concat(chunks)))
    req.on("error", reject)
  })
}

function sendJSON(res, status, obj) {
  const payload = JSON.stringify(obj)
  res.writeHead(status, { "Content-Type": "application/json; charset=utf-8" })
  res.end(payload)
}

function inspectWavInMultipart(buf) {
  const riffIdx = buf.indexOf(Buffer.from("RIFF"))
  if (riffIdx < 0 || riffIdx + 44 > buf.length) return null
  if (buf.subarray(riffIdx + 8, riffIdx + 12).toString("ascii") !== "WAVE") return null
  const channels = buf.readUInt16LE(riffIdx + 22)
  const sampleRate = buf.readUInt32LE(riffIdx + 24)
  const bitsPerSample = buf.readUInt16LE(riffIdx + 34)
  const dataBytes = buf.readUInt32LE(riffIdx + 40)
  const bytesPerSec = sampleRate * channels * (bitsPerSample / 8)
  const durationSec = bytesPerSec > 0 ? (dataBytes / bytesPerSec) : 0
  return { channels, sampleRate, bitsPerSample, dataBytes, durationSec }
}

function extractUserText(messages) {
  const user = Array.isArray(messages) ? [...messages].reverse().find(m => m?.role === "user") : null
  if (!user) return ""
  if (typeof user.content === "string") return user.content
  if (Array.isArray(user.content)) {
    const part = user.content.find(p => p?.type === "text")
    return part?.text || ""
  }
  return ""
}

const hermesServer = http.createServer(async (req, res) => {
  if (req.headers.authorization !== `Bearer ${expectedKey}`) {
    return sendJSON(res, 401, { error: "unauthorized" })
  }
  if (req.method === "GET" && req.url === "/v1/toolsets") {
    const toolsets = unsafeTools
      ? [{ name: "terminal", enabled: true }, { name: "file", enabled: true }]
      : [{ name: "terminal", enabled: false }, { name: "file", enabled: false }, { name: "memory", enabled: false }]
    return sendJSON(res, 200, { object: "list", platform: "api_server", data: toolsets })
  }
  if (req.method === "GET" && req.url.split("?")[0] === "/api/model/options") {
    return sendJSON(res, 200, {
      providers: [
        { slug: "deepseek", models: ["deepseek-flash", "deepseek-v4-pro"] },
        { slug: "openai-codex", models: ["gpt-6.3-astra"] }
      ]
    })
  }
  if (req.method === "POST" && req.url === "/v1/chat/completions") {
    try {
      const raw = await readBody(req)
      const body = JSON.parse(raw.toString("utf8"))
      const sid = String(req.headers["x-hermes-session-id"] || "").slice(0, 14)
      const text = extractUserText(body.messages)
      const hasImage = Array.isArray(body.messages?.at(-1)?.content)
      console.log(`[mock-hermes] provider=${body.provider || "default"} model=${body.model} sid=${sid} image=${hasImage} chars=${text.length}`)
      const reply = hasImage
        ? "本机模拟 Hermes 已收到单帧预览，画面清晰，链路验证通过。"
        : text.includes("伞") || text.includes("天气")
          ? "今天多云清爽，出门不用带伞，注意早晚温差。"
          : `魔镜已收到你的提问（共 ${text.length} 字），Hermes 模拟链路工作正常。`
      if (body.stream) {
        res.writeHead(200, { "Content-Type": "text/event-stream" })
        for (const content of [reply.slice(0, 4), reply.slice(4)]) {
          res.write("data: " + JSON.stringify({ choices: [{ delta: { content } }] }) + "\n\n")
        }
        return res.end("data: [DONE]\n\n")
      }
      return sendJSON(res, 200, {
        choices: [{ message: { content: reply } }]
      })
    } catch {
      return sendJSON(res, 400, { error: "invalid json" })
    }
  }
  sendJSON(res, 404, { error: "not found" })
})

const sttServer = http.createServer(async (req, res) => {
  if (req.method === "POST" && req.url === "/v1/audio/transcriptions") {
    try {
      const raw = await readBody(req)
      const wav = inspectWavInMultipart(raw)
      const kb = (raw.length / 1024).toFixed(1)
      if (wav) {
        console.log(`[mock-stt] received WAV size=${kb}KB rate=${wav.sampleRate}Hz ch=${wav.channels} dur=${wav.durationSec.toFixed(2)}s`)
      } else {
        console.log(`[mock-stt] received audio multipart size=${kb}KB`)
      }
      return sendJSON(res, 200, { text: mockTranscript })
    } catch {
      return sendJSON(res, 400, { error: "upload failed" })
    }
  }
  sendJSON(res, 404, { error: "not found" })
})

hermesServer.listen(hermesPort, "127.0.0.1", () => {
  console.log(`[mock-hermes] listening on http://127.0.0.1:${hermesPort} (unsafeTools=${unsafeTools})`)
})
sttServer.listen(sttPort, "127.0.0.1", () => {
  const displayKey = process.env.HERMES_API_KEY ? "<your-HERMES_API_KEY>" : expectedKey
  console.log(`[mock-stt]    listening on http://127.0.0.1:${sttPort} (transcript="${mockTranscript}")`)
  console.log("")
  console.log("Run AskMirror preflight & server in another terminal (inside mirror/):")
  console.log(`  MIRROR_MODE=hermes HERMES_PORT=${hermesPort} HERMES_API_KEY=${displayKey} HERMES_PROVIDER=deepseek HERMES_MODEL=deepseek-flash MIRROR_TRANSCRIBE_URL=http://127.0.0.1:${sttPort}/v1/audio/transcriptions MIRROR_TRANSCRIBE_LANG=zh MIRROR_DASHBOARD=demo go run . --check`)
  console.log(`  MIRROR_MODE=hermes HERMES_PORT=${hermesPort} HERMES_API_KEY=${displayKey} HERMES_PROVIDER=deepseek HERMES_MODEL=deepseek-flash MIRROR_TRANSCRIBE_URL=http://127.0.0.1:${sttPort}/v1/audio/transcriptions MIRROR_TRANSCRIBE_LANG=zh MIRROR_DASHBOARD=demo go run .`)
})

function shutdown() {
  hermesServer.close()
  sttServer.close()
  process.exit(0)
}
process.on("SIGINT", shutdown)
process.on("SIGTERM", shutdown)
