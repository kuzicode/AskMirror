import sys
from pathlib import Path
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "tools"))
from voice import Dialogue, Listener, after_keyword, is_incomplete_fragment, resolve_hotwords, utterance


class VoiceTests(unittest.TestCase):
    def setUp(self):
        self.events = []
        self.dialog = Dialogue(lambda *args: self.events.append(args))

    def test_trigger_and_follow_up(self):
        for phrase in ("嘿魔镜", "魔镜", "魔镜魔镜"):
            self.assertEqual(utterance(phrase), "")
            self.assertEqual(utterance(phrase + "，几点了"), "几点了")
        self.dialog.recognize(0, "不能上传", True)
        self.assertEqual(self.events, [])
        self.dialog.wake(2)
        self.dialog.recognize(3, "你好", True)
        self.dialog.tick(32.9)
        self.dialog.recognize(32.9, "再说一遍", True)
        self.dialog.tick(62.8)
        self.assertEqual(self.events[-1], ("question", "再说一遍"))
        self.dialog.tick(62.9)
        self.assertEqual(self.events[-1], ("exit",))
        self.assertIsNone(self.dialog.deadline)

    def test_silence_and_commands(self):
        self.dialog.wake(0)
        self.dialog.recognize(29, "", True)
        self.dialog.tick(30)
        self.assertIsNone(self.dialog.deadline)
        for phrase in ("退出", "闭嘴", "结束对话", "再见", "别说了", "魔镜，退出吧。"):
            self.dialog.wake(10)
            self.dialog.recognize(11, utterance(phrase), True)
            self.assertEqual(self.events[-1], ("exit",))
        self.dialog.wake(100)
        self.dialog.recognize(102, "怎么退出全屏", True)
        self.assertEqual(self.events[-1], ("question", "怎么退出全屏"))

    def test_privacy_boundary_before_asr(self):
        frames = [b"x" * 640] * 25 + [b"y" * 640] * 2 + [b"q" * 640]
        self.assertEqual(b"".join(after_keyword(frames, 28 * 640, [.4, 1])), b"q" * 640)
        for invalid in ([], [0], [float("nan")], [2]):
            self.assertEqual(list(after_keyword(frames, 28 * 640, invalid)), [])

    def test_detect_wake_then_stop(self):
        class Result:
            keyword = "魔镜"
            timestamps = [.02]

        class Fake:
            def __init__(self):
                self.keyword_spotter = self
                self.ready = False
                self.data = []

            def accept_waveform(self, rate, data):
                self.data.append(data)
                self.ready = True

            def create_stream(self):
                return self

            def decode_stream(self, stream):
                self.ready = False

            def is_ready(self, stream):
                return self.ready

            def get_result(self, stream):
                return Result() if self is kws else "退出"

            def is_endpoint(self, stream):
                return True

        kws, asr = Fake(), Fake()
        listener = Listener(kws, asr, lambda *e: self.events.append(e))
        listener.feed(b"x"*640, 0)
        self.assertEqual(asr.data, [])
        self.assertEqual(self.events, [("wake",)])
        listener.feed(b"q"*640, .04)
        self.assertEqual(self.events[-1], ("exit",))
        self.assertIsNone(listener.speech)
        self.assertEqual(len(listener.frames), 0)

    def test_filters_single_char_wake_bleed_and_merges_split_place_weather(self):
        self.dialog.wake(10.0)
        # Residual single characters after wake ("魔", "抹", "啊") must not be sent as questions.
        self.dialog.recognize(10.2, "魔", False)
        self.dialog.recognize(10.3, "魔", True)
        self.dialog.recognize(11.0, "啊", True)
        self.assertEqual(self.events, [("wake",)])

        # Live partial emits throttled hearing feedback.
        self.dialog.recognize(12.0, "浙江省", False)
        self.dialog.recognize(12.05, "浙江省杭", False)
        self.dialog.recognize(12.2, "浙江省杭州", False)
        self.assertIn(("speech",), self.events)
        self.assertIn(("hearing", "浙江省"), self.events)
        self.assertIn(("hearing", "浙江省杭州"), self.events)

        # Incomplete place fragment waits briefly and merges with trailing "的天气".
        self.dialog.recognize(12.5, "浙江省杭", True)
        self.assertFalse(any(e[0] == "question" for e in self.events))
        self.dialog.tick(12.9)
        self.assertFalse(any(e[0] == "question" for e in self.events))
        self.dialog.recognize(13.0, "的天气", True)
        self.assertEqual(self.events[-1], ("question", "浙江省杭的天气"))

        # Standalone incomplete fragment flushes once merge window expires.
        self.dialog.recognize(15.0, "帮我查一下", True)
        self.assertEqual(self.events[-1], ("hearing", "帮我查一下"))
        self.dialog.tick(15.9)
        self.assertEqual(self.events[-1], ("question", "帮我查一下"))

    def test_leave_homophone_and_hotwords_file(self):
        self.dialog.wake(0)
        self.dialog.recognize(1, "退书", True)
        self.assertEqual(self.events[-1], ("exit",))
        self.dialog.wake(2)
        self.dialog.recognize(3, "退书怎么办理", True)
        self.assertEqual(self.events[-1], ("question", "退书怎么办理"))
        self.assertTrue(is_incomplete_fragment("浙江省杭"))
        self.assertFalse(is_incomplete_fragment("你好"))
        self.assertTrue(Path(resolve_hotwords()).is_file())


if __name__ == "__main__":
    unittest.main()
