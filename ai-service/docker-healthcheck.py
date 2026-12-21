"""容器健康检查：确认 HTTP 存活，并确认容器数据目录当前可写可读。"""
import os
import sys
import tempfile
import urllib.request

PORT = os.getenv("AI_PORT", "8000")
DATA_DIR = os.getenv("AI_DATA_DIR", "/app/data")

try:
    with urllib.request.urlopen(f"http://127.0.0.1:{PORT}/v1/health", timeout=2) as response:
        if response.status != 200:
            sys.exit(1)

    os.makedirs(DATA_DIR, exist_ok=True)
    payload = b"healthcheck"
    fd, probe = tempfile.mkstemp(prefix=".health-", dir=DATA_DIR)
    try:
        os.write(fd, payload)
        os.fsync(fd)
    finally:
        os.close(fd)
    try:
        with open(probe, "rb") as handle:
            if handle.read() != payload:
                sys.exit(1)
    finally:
        os.unlink(probe)
except Exception as exc:
    print(f"healthcheck failed: {exc}", file=sys.stderr)
    sys.exit(1)
