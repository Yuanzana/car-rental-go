"""内容规范化、SHA-256 哈希与增量比对辅助。"""
import hashlib
import re
from collections import Counter


def normalize_text(text: str) -> str:
    text = (text or "").replace("\r\n", "\n").replace("\r", "\n")
    lines = [line.rstrip() for line in text.split("\n")]
    text = "\n".join(lines)
    text = re.sub(r"\n{3,}", "\n\n", text)
    return text.strip()


def content_hash(text: str) -> str:
    return hashlib.sha256(normalize_text(text).encode("utf-8")).hexdigest()


def match_unchanged(new_children: list, old_children: list) -> list[bool]:
    """按 contentHash 多重集合比对；返回每个新子块是否可直接复用（顺序一一对应）。"""
    old_hashes = Counter()
    for old in old_children or []:
        h = (old.get("contentHash") if isinstance(old, dict) else None) or ""
        if h:
            old_hashes[h] += 1
    flags: list[bool] = []
    for child in new_children:
        h = child.get("content_hash") if isinstance(child, dict) else getattr(child, "content_hash", "")
        if h and old_hashes[h] > 0:
            old_hashes[h] -= 1
            flags.append(True)
        else:
            flags.append(False)
    return flags
