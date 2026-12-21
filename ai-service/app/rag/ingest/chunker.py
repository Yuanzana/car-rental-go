"""父子块切分（struct-v1）。

- 按标题层级聚成节；节 > 1500 字在段落边界拆父块；相邻短节合并；
- 每个父块切 ~400 字子块，句子边界（。！？；/换行）断开，相邻重叠 50 字；
- 父块不足 400 字时，子块就是父块本身；
- 统一序号：父块与其子块在文档内连续编号，子块 parent_id = 父块 index。
"""
from app.core.tokens import estimate_tokens
from app.rag.errors import ChunkLimitError
from app.rag.ingest.hashing import content_hash

CHUNKER_VERSION = "struct-v1"
PARENT_MAX_CHARS = 1500
CHILD_TARGET_CHARS = 400
CHILD_OVERLAP_CHARS = 50
_SENTENCE_ENDS = "。！？；!?;\n"


class Chunk(dict):
    """既是 dict（可直接 JSON 序列化）又支持属性访问的块。"""

    @property
    def index(self):
        return self["index"]

    @property
    def level(self):
        return self["level"]

    @property
    def parent_id(self):
        return self.get("parent_id")

    @property
    def parent_index(self):
        return self.get("parent_id")

    @property
    def section_path(self):
        return self.get("section_path")

    @property
    def page_no(self):
        return self.get("page_no")

    @property
    def content(self):
        return self["content"]

    @property
    def token_count(self):
        return self["token_count"]

    @property
    def content_hash(self):
        return self["content_hash"]


def _compute_paths(blocks: list[dict]) -> list[tuple[dict, str]]:
    stack: list[tuple[int, str]] = []
    out: list[tuple[dict, str]] = []
    last_key: tuple[int, str] | None = None
    for block in blocks:
        text = (block.get("paragraph") or "").strip()
        if not text:
            continue
        level = int(block.get("level") or 0)
        heading = (block.get("heading") or "").strip()
        if level > 0 and heading and (level, heading) != last_key:
            while stack and stack[-1][0] >= level:
                stack.pop()
            stack.append((level, heading))
            last_key = (level, heading)
        if level == 0 and not heading and last_key is not None and "section_path" in block:
            last_key = None
        path = block.get("section_path")
        if path is None:
            path = " > ".join(t for _, t in stack) if stack else ""
        out.append((block, str(path)))
    return out


def _split_long_paragraph(text: str, limit: int) -> list[str]:
    if len(text) <= limit:
        return [text]
    parts: list[str] = []
    start = 0
    n = len(text)
    while start < n:
        end = min(start + limit, n)
        if end < n:
            cut = -1
            for i in range(end - 1, start + max(1, limit // 3) - 1, -1):
                if text[i] in _SENTENCE_ENDS:
                    cut = i + 1
                    break
            if cut > start:
                end = cut
        piece = text[start:end].strip()
        if piece:
            parts.append(piece)
        start = end
    return parts or [text[:limit]]


def _build_parent_protos(blocks: list[dict]) -> list[dict]:
    sections: list[dict] = []
    for block, path in _compute_paths(blocks):
        text = (block.get("paragraph") or "").strip()
        if not text:
            continue
        key = (int(block.get("level") or 0), (block.get("heading") or "").strip(), path)
        page = block.get("page_no")
        if sections and sections[-1]["key"] == key:
            sections[-1]["paragraphs"].append({"text": text, "page_no": page})
        else:
            sections.append(
                {
                    "key": key,
                    "section_path": path,
                    "level": key[0],
                    "heading": key[1],
                    "paragraphs": [{"text": text, "page_no": page}],
                }
            )

    protos: list[dict] = []
    for section in sections:
        current: list[dict] = []
        current_len = 0

        def flush() -> None:
            nonlocal current, current_len
            if not current:
                return
            text = "\n".join(p["text"] for p in current)
            page_no = next((p.get("page_no") for p in current if p.get("page_no") is not None), None)
            protos.append(
                {
                    "section_path": section["section_path"],
                    "level": section["level"],
                    "heading": section["heading"],
                    "page_no": page_no,
                    "text": text,
                }
            )
            current = []
            current_len = 0

        for para in section["paragraphs"]:
            text = para["text"]
            if len(text) > PARENT_MAX_CHARS:
                flush()
                for piece in _split_long_paragraph(text, PARENT_MAX_CHARS):
                    protos.append(
                        {
                            "section_path": section["section_path"],
                            "level": section["level"],
                            "heading": section["heading"],
                            "page_no": para.get("page_no"),
                            "text": piece,
                        }
                    )
                continue
            extra = len(text) + (1 if current else 0)
            if current and current_len + extra > PARENT_MAX_CHARS:
                flush()
            current.append(para)
            current_len += len(text) + (1 if len(current) > 1 else 0)
        flush()

    # 相邻短节合并成一个父块
    merged: list[dict] = []
    for proto in protos:
        if (
            merged
            and len(merged[-1]["text"]) + 1 + len(proto["text"]) <= PARENT_MAX_CHARS
            and merged[-1].get("_last_section") != proto["section_path"]
        ):
            prev = merged[-1]
            prev["text"] = prev["text"] + "\n" + proto["text"]
            prev["_last_section"] = proto["section_path"]
            if prev.get("page_no") is None:
                prev["page_no"] = proto.get("page_no")
        else:
            item = dict(proto)
            item["_last_section"] = proto["section_path"]
            merged.append(item)
    return merged


def split_children(text: str, target: int = CHILD_TARGET_CHARS, overlap: int = CHILD_OVERLAP_CHARS) -> list[str]:
    """把父块切成约 target 字的子块，句子边界断开，相邻重叠 overlap 字。"""
    text = (text or "").strip()
    n = len(text)
    if n <= target:
        return [text] if text else []
    chunks: list[str] = []
    pos = 0
    while pos < n:
        if n - pos <= target:
            piece = text[pos:].strip()
            if piece:
                chunks.append(piece)
            break
        limit = pos + target
        cut = -1
        for i in range(limit - 1, pos + max(1, target // 3) - 1, -1):
            if text[i] in _SENTENCE_ENDS:
                cut = i + 1
                break
        if cut <= pos:
            cut = limit
        piece = text[pos:cut].strip()
        if piece:
            chunks.append(piece)
        if cut >= n:
            break
        next_pos = max(cut - overlap, pos + 1)
        # 避免切出仅剩重叠部分的重复尾块
        if n - next_pos <= overlap:
            break
        pos = next_pos
    return chunks


def chunk_blocks(
    blocks: list[dict], max_child_chunks: int | None = None
) -> list[Chunk]:
    protos = _build_parent_protos(blocks)
    chunks: list[Chunk] = []
    index = 0
    child_count = 0
    for proto in protos:
        text = proto["text"].strip()
        if not text:
            continue
        section_path = (proto.get("section_path") or "")[:512] or None
        page_no = proto.get("page_no")
        parent_index = index
        index += 1
        chunks.append(
            Chunk(
                index=parent_index,
                level="PARENT",
                parent_id=None,
                section_path=section_path,
                page_no=page_no,
                content=text,
                token_count=estimate_tokens(text),
                content_hash=content_hash(text),
            )
        )
        for child_text in split_children(text):
            child_count += 1
            if max_child_chunks is not None and child_count > max_child_chunks:
                raise ChunkLimitError(child_count)
            chunks.append(
                Chunk(
                    index=index,
                    level="CHILD",
                    parent_id=parent_index,
                    section_path=section_path,
                    page_no=page_no,
                    content=child_text,
                    token_count=estimate_tokens(child_text),
                    content_hash=content_hash(child_text),
                )
            )
            index += 1
    return chunks
