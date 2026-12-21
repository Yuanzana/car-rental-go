"""整理检索结果：去重、相邻子块合并、扩父块、预算截断、编号与 sources 对齐。"""
from app.tools.sanitize import _untrusted_text


def _rank_key(cand: dict) -> tuple:
    grade_rank = 0 if cand.get("grade") == "relevant" else 1
    rerank_rank = cand.get("rerankRank")
    fused_rank = cand.get("fusedRank")
    return (
        grade_rank,
        rerank_rank if rerank_rank is not None else 10**6,
        fused_rank if fused_rank is not None else 10**6,
        int(cand.get("chunkId") or 0),
    )


def _group_segments(kept: list[dict], parents: dict[int, dict]) -> list[dict]:
    groups: dict[object, list[dict]] = {}
    for cand in kept:
        parent_id = cand.get("parentId")
        key = ("parent", int(parent_id)) if parent_id is not None else ("chunk", int(cand["chunkId"]))
        groups.setdefault(key, []).append(cand)

    segments: list[dict] = []
    for key, children in groups.items():
        if key[0] == "chunk":
            runs = [children]
        else:
            ordered = sorted(
                children,
                key=lambda c: (
                    int(c["chunkIndex"]) if isinstance(c.get("chunkIndex"), int) else 0,
                    int(c["chunkId"]),
                ),
            )
            runs = []
            current: list[dict] = []
            prev_idx: int | None = None
            for child in ordered:
                idx = child.get("chunkIndex")
                idx = int(idx) if isinstance(idx, (int, float)) or (isinstance(idx, str) and idx.isdigit()) else None
                if current and prev_idx is not None and idx is not None and idx != prev_idx + 1:
                    runs.append(current)
                    current = []
                current.append(child)
                prev_idx = idx
            if current:
                runs.append(current)

        for run in runs:
            parent_id = run[0].get("parentId")
            parent = parents.get(int(parent_id)) if parent_id is not None else None
            if parent and parent.get("content"):
                content = str(parent["content"])
                section_path = parent.get("sectionPath") or parent.get("section_path") or run[0].get("sectionPath")
                title = parent.get("title") or run[0].get("title") or ""
                version = parent.get("version") or run[0].get("version") or ""
                doc_id = parent.get("docId") or run[0].get("docId")
            else:
                content = "\n".join(str(c.get("text") or "") for c in run if c.get("text"))
                section_path = run[0].get("sectionPath")
                title = run[0].get("title") or ""
                version = run[0].get("version") or ""
                doc_id = run[0].get("docId")
            grades = [c.get("grade") for c in run]
            grade = "relevant" if "relevant" in grades else "partial"
            scores = [c.get("rerankScore") for c in run if c.get("rerankScore") is not None]
            score = max(scores) if scores else None
            segments.append(
                {
                    "children": run,
                    "chunkIds": [int(c["chunkId"]) for c in run],
                    "docId": int(doc_id) if doc_id is not None else 0,
                    "title": title,
                    "version": version,
                    "sectionPath": section_path,
                    "content": content,
                    "grade": grade,
                    "score": score,
                    "rankKey": min(_rank_key(c) for c in run),
                }
            )
    segments.sort(key=lambda seg: seg["rankKey"])
    return segments


def _kb_header(n: int, title: str, version: str, section_path: str | None) -> str:
    title_text = _untrusted_text(title or "", 120) or "未知来源"
    version_text = _untrusted_text(version or "", 20)
    label = f"{title_text} {version_text}".strip()
    section = _untrusted_text(section_path or "", 160).strip()
    if section:
        return f"【资料{n}｜{label}｜{section}】"
    return f"【资料{n}｜{label}】"


def assemble_kb(
    kept: list[dict],
    parents: dict[int, dict] | None = None,
    budget_chars: int = 5000,
) -> dict:
    parents = parents or {}
    if not kept:
        return {
            "context": "",
            "sources": [],
            "hits": [],
            "kept_items": [],
            "selected_count": 0,
        }
    segments = _group_segments(kept, parents)
    lines: list[str] = []
    sources: list[dict] = []
    hits: list[dict] = []
    selected_children: list[dict] = []
    total_len = 0
    for seg in segments:
        n = len(sources) + 1
        header = _kb_header(n, seg["title"], seg["version"], seg["sectionPath"])
        content_raw = str(seg.get("content") or "").strip()
        content_safe = _untrusted_text(content_raw)
        line = header + content_safe
        extra = len(line) + (1 if lines else 0)
        if total_len + extra > budget_chars:
            if not lines and budget_chars > len(header):
                available = max(0, budget_chars - len(header))
                content_safe = content_safe[:available]
                line = header + content_safe
            else:
                break
        lines.append(line)
        total_len += len(line) + (1 if len(lines) > 1 else 0)
        source = {
            "type": "KB",
            "docId": int(seg["docId"]),
            "title": _untrusted_text(seg["title"] or "", 120),
            "version": _untrusted_text(seg["version"] or "", 20),
        }
        if seg.get("sectionPath"):
            source["sectionPath"] = _untrusted_text(seg["sectionPath"], 200)
        source["chunkIds"] = list(seg["chunkIds"])
        if seg.get("score") is not None:
            source["score"] = float(seg["score"])
        sources.append(source)
        selected_children.extend(seg["children"])
        score = seg.get("score")
        if score is None:
            first = seg["children"][0]
            score = first.get("fusedScore")
        hits.append(
            {
                "content": content_safe,
                "source": _untrusted_text(seg["title"] or "", 120),
                "score": float(score) if score is not None else 0.0,
            }
        )
    selected_children.sort(key=_rank_key)
    kept_items = []
    for cand in selected_children:
        kept_items.append(
            {
                "chunkId": int(cand["chunkId"]),
                "docId": int(cand.get("docId") or 0),
                "title": _untrusted_text(cand.get("title") or "", 120),
                "sectionPath": cand.get("sectionPath"),
                "grade": cand.get("grade"),
                "rerankScore": cand.get("rerankScore"),
            }
        )
    return {
        "context": "\n".join(lines),
        "sources": sources,
        "hits": hits,
        "kept_items": kept_items,
        "selected_count": len(kept_items),
    }


def assemble_web(pieces: list[dict], budget_chars: int = 5000) -> dict:
    lines: list[str] = []
    sources: list[dict] = []
    hits: list[dict] = []
    total_len = 0
    selected = 0
    for piece in pieces or []:
        n = len(sources) + 1
        title = _untrusted_text(piece.get("title") or "未命名网页", 160)
        site = _untrusted_text(piece.get("site") or "", 80)
        url = str(piece.get("url") or "")
        content_safe = _untrusted_text(piece.get("text") or "")
        if not content_safe:
            continue
        fetched_at = piece.get("fetched_at") or ""
        header = f"【网络资料{n}｜{site}｜{title}】"
        suffix = f"（链接：{url}；抓取时间：{fetched_at}）" if fetched_at else f"（链接：{url}）"
        line = header + content_safe + suffix
        extra = len(line) + (1 if lines else 0)
        if total_len + extra > budget_chars:
            if not lines and budget_chars > len(header) + len(suffix):
                available = max(0, budget_chars - len(header) - len(suffix))
                content_safe = content_safe[:available]
                line = header + content_safe + suffix
            else:
                break
        lines.append(line)
        total_len += len(line) + (1 if len(lines) > 1 else 0)
        selected += 1
        snippet = _untrusted_text(piece.get("snippet") or piece.get("text") or "", 300)
        sources.append(
            {
                "type": "WEB",
                "title": title,
                "url": url,
                "site": site,
                "snippet": snippet,
            }
        )
        hits.append(
            {
                "content": content_safe,
                "source": title,
                "score": float(piece.get("score") or 0.0),
            }
        )
    return {
        "context": "\n".join(lines),
        "sources": sources,
        "hits": hits,
        "kept_items": [],
        "selected_count": selected,
    }
