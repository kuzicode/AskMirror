from pathlib import Path
import runpy
import tempfile
import unittest


read_chat = runpy.run_path(str(Path(__file__).resolve().parents[2] / "deploy/telegram_office.py"))["private_chat"]


class PrivateChatTests(unittest.TestCase):
    def test_private_only(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "fixture"
            source = ("TELEGRAM_BOT_TOKEN=1:fixture\nTELEGRAM_ALLOWED_USERS=123\n"
                      "TELEGRAM_ALLOWED_CHATS=123\nTELEGRAM_PROXY=http://127.0.0.1:17891\n")
            path.write_text(source)
            path.chmod(0o600)
            self.assertEqual(read_chat(path)["TELEGRAM_ALLOW_ALL_USERS"], "false")
            for bad in (source.replace("CHATS=123", "CHATS=-123"), source.replace("123", "*"),
                        source + "TELEGRAM_GUEST_MODE=true", source + "TELEGRAM_ALLOW_BOTS=true",
                        source + "TELEGRAM_ALLOWED_USERS=123", source + "GATEWAY_ALLOW_ALL_USERS=1",
                        source.replace("127.0.0.1", "example.org")):
                path.write_text(bad)
                with self.assertRaises(ValueError):
                    read_chat(path)
            path.write_text(source)
            path.chmod(0o644)
            with self.assertRaises(ValueError):
                read_chat(path)
