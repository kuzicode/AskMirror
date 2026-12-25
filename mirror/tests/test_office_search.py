from pathlib import Path
import runpy
import unittest
from unittest.mock import MagicMock

plugin = Path(__file__).resolve().parents[2] / "deploy" / "office-search" / "__init__.py"
search_hits = runpy.run_path(str(plugin))["search_hits"]


class SearchTests(unittest.TestCase):
    def test_feed(self):
        get = MagicMock()
        response = get.return_value.__enter__.return_value
        response.status_code = 200
        response.iter_content.return_value = [
            b"<rss><channel><item><link>file:///private</link><title>wrong</title></item>",
            b"<item><title>A</title><link>https://example.org/a</link><description>body</description></item>",
            b"<item><title>B</title><link>https://example.org/b</link></item></channel></rss>",
        ]
        self.assertEqual(search_hits("example", 1, get), [("A", "https://example.org/a", "body", 1)])
        self.assertFalse(get.call_args.kwargs["allow_redirects"])
        self.assertEqual(get.call_args.kwargs["params"]["q"], "example")
        for bad in (b'<!DOCTYPE rss>', b'x' * 262145):
            response.iter_content.return_value = [bad]
            with self.assertRaises(ValueError):
                search_hits("sample", 1, get)
        response.status_code = 302
        with self.assertRaises(ValueError):
            search_hits("sample", 1, get)
