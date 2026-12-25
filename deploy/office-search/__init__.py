"""Hermes web_search provider for the office network. No API key or cookies."""
from urllib.parse import urlsplit
from xml.etree import ElementTree

LIMIT = 256 * 1024


def search_hits(query, limit, get):
    with get("https://cn.bing.com/search", params={"format": "rss", "q": query},
             stream=True, allow_redirects=False, timeout=(3, 5)) as response:
        if response.status_code != 200:
            raise ValueError("search unavailable")
        data = bytearray()
        for part in response.iter_content(8192):
            data.extend(part)
            if len(data) > LIMIT:
                raise ValueError("oversized response")
    if b"<!DOCTYPE" in data.upper() or b"\0" in data:
        raise ValueError("unexpected document")
    hits = []
    for item in ElementTree.fromstring(data).findall("./channel/item"):
        link, title = item.findtext("link", "").strip(), item.findtext("title", "").strip()
        url = urlsplit(link)
        if not title or url.scheme not in ("http", "https") or not url.hostname or url.username:
            continue
        hits.append((title[:200], link[:2048], item.findtext("description", "")[:600], len(hits)+1))
        if len(hits) >= max(1, min(10, limit)):
            break
    return hits


def register(ctx):
    import requests
    from plugins.web._common import BaseWebSearchProvider, search_fail, search_ok, setup_schema, title_hit

    class OfficeSearch(BaseWebSearchProvider):
        NAME = "office-search"
        DISPLAY_NAME = "Bing RSS"

        def is_available(self):
            return True

        def search(self, query, limit=5):
            try:
                rows = search_hits(query, limit, requests.get)
            except (requests.RequestException, ElementTree.ParseError, ValueError):
                return search_fail("Search unavailable")
            return search_ok([title_hit(*row) for row in rows])

        def get_setup_schema(self):
            return setup_schema(self.DISPLAY_NAME, "Search only", "Public search feed")

    ctx.register_web_search_provider(OfficeSearch())
