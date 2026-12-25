"""PipeWire -> local keyword spotting -> streaming ASR. stdout is a private pipe."""
import atexit
import collections
import ctypes
import json
import math
import os
from pathlib import Path
import re
import select
import signal
import subprocess
import sys
import tempfile
import time

RATE = 16000
IDLE_SECONDS = 30
WAKE_GUARD_SECONDS = 0.45
MERGE_WINDOW_SECONDS = 0.85
HEARING_INTERVAL_SECONDS = 0.12

# A two-syllable word is often written as a homophone by the small ASR.
NAME = r"(?:嘿|嗨|黑|哎)?[魔磨模墨摩莫膜][镜境静经京晶景井净精径敬]"
ADDRESS = re.compile(r"^(?:" + NAME + r"){1,2}")
LEAVE = re.compile(
    r"(?:请|好了)?(?:退出(?:对话|聊天|去)?|闭嘴|别说了|结束(?:对话|聊天)?|再见|退下|退书|停止(?:对话|聊天)?)(?:吧|啊|啦|了)?"
)
TRIM = "，。！？,.!?、：: "
NOISE_SINGLE = frozenset("魔磨模墨摩莫膜抹镜境静嘿嗨啊嗯哦呃呢呀哇哈吧嘛噢喔哎唉诶哼往")
INCOMPLETE_TAIL = re.compile(
    r"(?:的|地|得|省|市|州|县|区|帮我|帮忙|请问|查一下|查查|查询|看看|问一下|告诉我|关于|还有|以及|或者)$"
)
PROVINCE_HEAD = re.compile(
    r"^(?:北京|上海|天津|重庆|河北|山西|辽宁|吉林|黑龙江|江苏|浙江|安徽|福建|江西|山东|河南|湖北|湖南|"
    r"广东|广西|海南|四川|贵州|云南|陕西|甘肃|青海|台湾|内蒙古|宁夏|新疆|西藏|香港|澳门)"
)
COMPLETE_HINT = re.compile(
    r"(?:天气|气温|温度|下雨|带伞|几度|多少度|冷|热|湿度|体感|停下|取消|退出|计时|几点|大盘|行情|"
    r"怎么样|如何|吗|呢|什么|谁|哪里|在哪|怎么|为什么)"
)


def utterance(text):
    text = "".join(text.split()).strip(TRIM)
    return ADDRESS.sub("", text).strip(TRIM)


def is_incomplete_fragment(text):
    if not text or LEAVE.fullmatch(text):
        return False
    if INCOMPLETE_TAIL.search(text):
        return True
    if len(text) <= 5 and PROVINCE_HEAD.match(text) and not COMPLETE_HINT.search(text):
        return True
    return False


def after_keyword(frames, total, times):
    # The detector reports the last phoneme before its lookahead is consumed.
    # Crop PCM before ASR, never use a guessed homophone to fence private audio.
    if not times or not math.isfinite(times[-1]) or times[-1] <= 0:
        return
    boundary = math.ceil((times[-1] + .08) * RATE)
    position = total - sum(map(len, frames))
    for frame in frames:
        start = max(0, boundary - position)
        if start < len(frame):
            yield frame[start:]
        position += len(frame)


class Dialogue:
    def __init__(self, emit):
        self.emit = emit
        self.deadline = None
        self.woke_at = None
        self.partial = ""
        self.pending = ""
        self.pending_at = None
        self.last_hearing_at = -1.0
        self.last_hearing_text = ""

    def wake(self, now):
        self.partial = ""
        self.pending = ""
        self.pending_at = None
        self.last_hearing_text = ""
        self.woke_at = now
        self.deadline = now + IDLE_SECONDS
        self.emit("wake")

    def finish(self):
        self.deadline = None
        self.woke_at = None
        self.partial = ""
        self.pending = ""
        self.pending_at = None
        self.last_hearing_text = ""
        self.emit("exit")

    def _flush_pending(self):
        if not self.pending:
            return
        text = self.pending[:500]
        self.pending = ""
        self.pending_at = None
        self.last_hearing_text = ""
        self.emit("question", text)

    def tick(self, now):
        if self.deadline is None:
            return
        if self.pending and self.pending_at is not None and not self.partial:
            if now - self.pending_at >= MERGE_WINDOW_SECONDS:
                self._flush_pending()
        if now >= self.deadline:
            if self.pending:
                self._flush_pending()
            self.finish()

    def recognize(self, now, text, final):
        if self.deadline is None:
            return
        if not final:
            if not text or text == self.partial:
                return
            if len(text) == 1 and text in NOISE_SINGLE and not self.pending and self.woke_at is not None:
                if now - self.woke_at <= WAKE_GUARD_SECONDS:
                    return
            if not self.partial and not self.pending:
                self.emit("speech")
            self.partial = text
            self.deadline = now + IDLE_SECONDS
            preview = (self.pending + text)[:120]
            if preview != self.last_hearing_text and (
                self.last_hearing_at < 0 or now - self.last_hearing_at >= HEARING_INTERVAL_SECONDS
            ):
                self.last_hearing_at = now
                self.last_hearing_text = preview
                self.emit("hearing", preview)
            return

        if LEAVE.fullmatch(text):
            self.finish()
            return
        if not text:
            if self.partial and not self.pending:
                self.emit("wake")
            self.partial = ""
            return
        if len(text) == 1 and text in NOISE_SINGLE and not self.pending:
            self.partial = ""
            return

        combined = (self.pending + text).strip(TRIM)
        self.pending = ""
        self.pending_at = None
        self.partial = ""
        self.last_hearing_text = ""
        self.deadline = now + IDLE_SECONDS

        if is_incomplete_fragment(combined):
            self.pending = combined
            self.pending_at = now
            self.emit("hearing", combined[:120])
            return
        self.emit("question", combined[:500])


def resolve_hotwords(extra_path=None):
    bundled = Path(__file__).with_name("hotwords.txt")
    sources = []
    if bundled.is_file():
        sources.append(bundled)
    if extra_path:
        extra = Path(extra_path)
        if extra.is_file():
            sources.append(extra)
    if not sources:
        return ""
    if len(sources) == 1:
        return str(sources[0])
    lines = []
    seen = set()
    for src in sources:
        for raw in src.read_text(encoding="utf-8", errors="ignore").splitlines():
            line = raw.strip()
            if not line or line.startswith("#") or line in seen:
                continue
            seen.add(line)
            lines.append(line)
            if len(lines) >= 256:
                break
    if not lines:
        return ""
    runtime_dir = os.environ.get("XDG_RUNTIME_DIR")
    temp_dir = runtime_dir if runtime_dir and os.path.isdir(runtime_dir) and os.access(runtime_dir, os.W_OK) else None
    fd, temp_path = tempfile.mkstemp(prefix="askmirror-hw-", suffix=".txt", dir=temp_dir)
    with os.fdopen(fd, "w", encoding="utf-8") as handle:
        handle.write("\n".join(lines) + "\n")
    atexit.register(lambda p=temp_path: os.path.exists(p) and os.unlink(p))
    return temp_path


def models(root, extra_hotwords=None):
    import sherpa_onnx as sherpa

    def files(kind):
        directory = root / kind
        return {name: str(directory / (name + ".onnx")) for name in ("encoder", "decoder", "joiner")} | {
            "tokens": str(directory / "tokens.txt"), "num_threads": 1}

    kws = sherpa.KeywordSpotter(
        **files("kws"), keywords_file=str(Path(__file__).with_name("wake-words.txt")),
        keywords_score=2.0, keywords_threshold=0.20, num_trailing_blanks=1)
    asr_opts = {
        "enable_endpoint_detection": True,
        "rule1_min_trailing_silence": 1.8,
        "rule2_min_trailing_silence": 1.05,
        "rule3_min_utterance_length": 20,
    }
    hw_file = resolve_hotwords(extra_hotwords)
    if hw_file:
        asr_opts.update({
            "decoding_method": "modified_beam_search",
            "max_active_paths": 4,
            "modeling_unit": "cjkchar",
            "hotwords_file": hw_file,
            "hotwords_score": 1.8,
        })
    asr = sherpa.OnlineRecognizer.from_transducer(**files("asr"), **asr_opts)
    return kws, asr


class Listener:
    def __init__(self, kws, asr, emit):
        self.kws, self.asr = kws, asr
        self.dialogue = Dialogue(emit)
        self.standby()

    def standby(self):
        self.keyword = self.kws.create_stream()
        self.frames = collections.deque(maxlen=35)  # 1.4 s, overwritten in RAM
        self.speech = None
        self.total = 0

    def feed(self, audio, now):
        self.dialogue.tick(now)
        if self.dialogue.deadline is None:
            if self.speech is not None:
                self.standby()
            self.frames.append(audio)
            self.total += len(audio)
            self.keyword.accept_waveform(RATE, audio)
            while self.kws.is_ready(self.keyword):
                self.kws.decode_stream(self.keyword)
                # get_result consumes the match. Read timestamps in the same call.
                result = self.kws.keyword_spotter.get_result(self.keyword)
                if result.keyword.strip():
                    self.dialogue.wake(now)
                    self.speech = self.asr.create_stream()
                    for frame in after_keyword(self.frames, self.total, result.timestamps):
                        self.speech.accept_waveform(RATE, frame)
                    self.frames.clear()
                    self.keyword = None
                    break
            return
        self.speech.accept_waveform(RATE, audio)
        while self.asr.is_ready(self.speech):
            self.asr.decode_stream(self.speech)
            final = self.asr.is_endpoint(self.speech)
            text = utterance(self.asr.get_result(self.speech))
            self.dialogue.recognize(now, text, final)
            if self.dialogue.deadline is None:
                self.standby()
                break
            if final:
                self.asr.reset(self.speech)


def emit(state, text=""):
    print(json.dumps({"state": state, "text": text}, ensure_ascii=False), flush=True)


def bind_parent(parent):
    # Linux: release the input even if the supervising process is killed.
    if ctypes.CDLL(None).prctl(1, signal.SIGTERM, 0, 0, 0) or os.getppid() != parent:
        raise SystemExit(1)


def microphone():
    info = subprocess.check_output(["wpctl", "inspect", "@DEFAULT_AUDIO_SOURCE@"], text=True, timeout=3)
    if not re.search(r'node\.description = "[^"]*\bUM10\b', info):
        raise RuntimeError("expected USB microphone unavailable")
    serial = re.search(r'object\.serial = "(\d+)"', info)[1]
    # Match the original PipeWire device, never fall back to another microphone.
    args = ["pw-record", "--target", serial, "--raw", "--rate=16000", "--channels=1",
            "--format=s16", "--properties={ node.dont-reconnect = true }", "-"]
    parent = os.getpid()
    return subprocess.Popen(args, stdout=subprocess.PIPE, bufsize=0, preexec_fn=lambda: bind_parent(parent))


def main():
    bind_parent(int(sys.argv[2]))
    extra_hotwords = sys.argv[3] if len(sys.argv) > 3 and sys.argv[3] else None
    import numpy as np
    listener = Listener(*models(Path(sys.argv[1]), extra_hotwords), emit)
    with microphone() as process:
        try:
            data = bytearray()
            heartbeat = 0
            while True:
                if not select.select([process.stdout], [], [], 3)[0]:
                    raise TimeoutError("audio stalled")
                block = process.stdout.read(1280 - len(data))
                if not block:
                    raise EOFError("microphone disconnected")
                data.extend(block)
                if len(data) < 1280:
                    continue
                now = time.monotonic()
                if now >= heartbeat:
                    emit("ready" if heartbeat == 0 else "beat")
                    heartbeat = now + 3
                listener.feed(np.frombuffer(data, dtype="<i2").astype(np.float32) / 32768, now)
                data.clear()
        finally:
            process.terminate()
            try:
                process.wait(timeout=1)
            except subprocess.TimeoutExpired:
                process.kill()


if __name__ == "__main__":
    main()
