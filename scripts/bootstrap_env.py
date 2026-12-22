#!/usr/bin/env python3
"""Create or harden the local .env without overwriting real AI provider keys.

Usage:
    python scripts/bootstrap_env.py

Existing strong JWT secrets and API keys are preserved. Missing or weak database /
Redis passwords (including the old ``change-me`` placeholders) are regenerated.
Demo accounts are opt-in: they stay disabled unless the operator explicitly
enables them and sets a non-placeholder password. For an existing demo setup,
the current opt-in value in .env is preserved.
Only variable names are printed; secret values never leave .env.
"""
from __future__ import annotations

import os
import re
import secrets
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
ENV = ROOT / ".env"
EXAMPLE = ROOT / ".env.example"

# name -> (generated length in hex characters, minimum acceptable length)
GENERATED = {
    "DB_ROOT_PASSWORD": (48, 16),
    "DB_PASSWORD": (48, 16),
    "REDIS_PASSWORD": (48, 16),
    "APP_JWT_SECRET": (64, 32),
    "APP_INTERNAL_SECRET": (64, 32),
}
DEFAULTS = {"DB_USERNAME": "car_app"}


def weak(value: str, minimum: int) -> bool:
    lowered = value.strip().lower()
    if not lowered or len(lowered) < minimum:
        return True
    markers = ("change-me", "please-change", "replace-with", "replace_with", "changeme", "example", "default")
    return any(marker in lowered for marker in markers)


def random_hex(length: int) -> str:
    return secrets.token_hex((length + 1) // 2)[:length]


def secure_permissions() -> None:
    """Best-effort: owner-only permissions for the file containing secrets (No-op on Windows)."""
    try:
        os.chmod(ENV, 0o600)
    except OSError:
        pass


if not ENV.exists():
    if not EXAMPLE.exists():
        raise SystemExit("缺少 .env.example，无法初始化 .env")
    ENV.write_text(EXAMPLE.read_text(encoding="utf-8"), encoding="utf-8")
    secure_permissions()
    print("created .env from .env.example")

raw = ENV.read_text(encoding="utf-8")
lines = raw.splitlines()
values: dict[str, str] = {}
for line in lines:
    match = re.match(r"^\s*([A-Za-z_][A-Za-z0-9_]*)\s*=(.*)$", line)
    if match:
        values[match.group(1)] = match.group(2).strip()

changed: list[str] = []
for name, (length, minimum) in GENERATED.items():
    if weak(values.get(name, ""), minimum):
        values[name] = random_hex(length)
        changed.append(name)

# Two JWT secrets must never be equal (backend SecretGuard also enforces this).
if values["APP_JWT_SECRET"] == values["APP_INTERNAL_SECRET"]:
    values["APP_INTERNAL_SECRET"] = random_hex(64)
    if "APP_INTERNAL_SECRET" not in changed:
        changed.append("APP_INTERNAL_SECRET")

for name, default in DEFAULTS.items():
    if not values.get(name, "").strip():
        values[name] = default
        changed.append(name)

# 演示账号必须显式启用：即使本地也默认关闭，避免没有口令的演示账号被无意部署。
if not values.get("DEMO_ACCOUNTS_ENABLED", "").strip():
    values["DEMO_ACCOUNTS_ENABLED"] = "false"
    changed.append("DEMO_ACCOUNTS_ENABLED")
if values["DEMO_ACCOUNTS_ENABLED"].strip().lower() in ("1", "true", "yes", "on"):
    if weak(values.get("DEMO_ACCOUNT_PASSWORD", ""), 16):
        values["DEMO_ACCOUNT_PASSWORD"] = random_hex(32)
        changed.append("DEMO_ACCOUNT_PASSWORD")
elif "DEMO_ACCOUNT_PASSWORD" not in values:
    values["DEMO_ACCOUNT_PASSWORD"] = ""

seen: set[str] = set()
out: list[str] = []
for line in lines:
    match = re.match(r"^\s*([A-Za-z_][A-Za-z0-9_]*)\s*=", line)
    if match and match.group(1) in values:
        key = match.group(1)
        if key not in seen:
            out.append(f"{key}={values[key]}")
            seen.add(key)
    else:
        out.append(line)

missing = [key for key in values if key not in seen]
if missing:
    if out and out[-1].strip():
        out.append("")
    out.append("# 由 scripts/bootstrap_env.py 补充的安全配置（不要提交 .env）")
    out.extend(f"{key}={values[key]}" for key in missing)

ENV.write_text("\n".join(out) + "\n", encoding="utf-8")
secure_permissions()
if changed:
    print("updated: " + ", ".join(changed))
else:
    print(".env already has strong values; nothing changed")
