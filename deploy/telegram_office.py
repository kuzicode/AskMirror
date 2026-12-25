"""Launch the native Hermes adapters with a single trusted Telegram DM."""
import os
from pathlib import Path
import re
import stat
import sys


def private_chat(path):
    info = path.stat()
    if info.st_uid != os.getuid() or not stat.S_ISREG(info.st_mode) or info.st_mode & 0o077:
        raise ValueError("unsafe file permissions")
    env = {}
    for line in path.read_text().splitlines():
        if not line or line.startswith("#"):
            continue
        key, sep, value = line.partition("=")
        if not sep or key in env:
            raise ValueError("invalid setting")
        env[key] = value
    user = env.get("TELEGRAM_ALLOWED_USERS", "")
    token = env.get("TELEGRAM_BOT_TOKEN", "")
    if not re.fullmatch("[1-9][0-9]{0,18}", user) or user != env.get("TELEGRAM_ALLOWED_CHATS"):
        raise ValueError("expected one private chat")
    if not re.fullmatch("[0-9]+:[a-zA-Z0-9_-]+", token):
        raise ValueError("invalid token format")
    if env.get("TELEGRAM_PROXY") != "http://127.0.0.1:17891":
        raise ValueError("unexpected proxy")
    safe = {"TELEGRAM_BOT_TOKEN": token, "TELEGRAM_ALLOWED_USERS": user,
            "TELEGRAM_ALLOWED_CHATS": user, "TELEGRAM_PROXY": env["TELEGRAM_PROXY"]}
    for key in ("TELEGRAM_ALLOW_ALL_USERS", "TELEGRAM_ALLOW_BOTS", "TELEGRAM_GUEST_MODE"):
        if env.get(key, "false").lower() not in ("false", "0", "off", "no"):
            raise ValueError("invalid access scope")
        safe[key] = "false"
    if env.keys() - safe.keys():
        raise ValueError("unexpected setting")
    return safe


if __name__ == "__main__":
    home = Path.home()
    binary = home / ".local/share/askmirror/venv-1.1.0/bin/hermes"
    clean = {k: v for k, v in os.environ.items() if not k.startswith("TELEGRAM_")
             and k not in ("GATEWAY_ALLOW_ALL_USERS", "GATEWAY_ALLOWED_USERS")}
    try:
        clean.update(private_chat(home / ".config/askmirror/telegram.env"))
    except (OSError, ValueError):
        print("Telegram private chat not configured, continuing with mirror only", file=sys.stderr)
    os.execve(binary, [str(binary), "gateway", "run"], clean)
