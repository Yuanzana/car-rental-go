"""文件解析：PDF / DOCX / Markdown / TXT → 带层级的段落列表。

统一输出：list[dict]，每项包含 level / heading / paragraph / page_no / section_path。
"""
import io
import logging
import re
import zipfile
from typing import Any

from app.core.config import settings
from app.rag.errors import ParseError

log = logging.getLogger(__name__)

PARSER_VERSION = "parser-v1"
_MD_HEADING = re.compile(r"^(#{1,6})\s+(.+?)\s*#*\s*$")
_DOCX_HEADING = re.compile(r"^(?:heading|标题)\s*([1-6])$", re.IGNORECASE)
_MIN_PDF_CHARS = 20


def _push_heading(stack: list[tuple[int, str]], level: int, title: str) -> str:
    while stack and stack[-1][0] >= level:
        stack.pop()
    stack.append((level, title))
    return " > ".join(t for _, t in stack)


def _append_block(
    blocks: list[dict],
    stack: list[tuple[int, str]],
    level: int,
    heading: str,
    paragraph: str,
    page_no: int | None = None,
    section_path: str | None = None,
) -> None:
    text = (paragraph or "").strip()
    if not text:
        return
    path = section_path
    if path is None:
        path = " > ".join(t for _, t in stack) if stack else ""
    blocks.append(
        {
            "level": level,
            "heading": heading,
            "paragraph": text,
            "page_no": page_no,
            "section_path": path,
        }
    )


def blocks_full_text(blocks: list[dict]) -> str:
    parts: list[str] = []
    last_heading: tuple[int, str] | None = None
    for block in blocks:
        level = int(block.get("level") or 0)
        heading = (block.get("heading") or "").strip()
        if heading and level > 0 and last_heading != (level, heading):
            parts.append(heading)
            last_heading = (level, heading)
        text = (block.get("paragraph") or "").strip()
        if text:
            parts.append(text)
    return "\n".join(parts)


def _check_extracted_chars(chars: int) -> None:
    limit = int(settings.kb_max_extracted_chars or 0)
    if limit > 0 and chars > limit:
        raise ParseError(f"文档提取文本超过上限（{limit} 字），请拆分后重新上传")


def _check_pdf_page_count(page_count: int) -> None:
    limit = int(settings.kb_pdf_max_pages or 0)
    if limit > 0 and page_count > limit:
        raise ParseError(f"PDF 页数超过上限（{limit} 页），请拆分后重新上传")


def _check_docx_expanded_size(data: bytes) -> None:
    limit = int(settings.kb_docx_max_expanded_bytes or 0)
    if limit <= 0:
        return
    try:
        with zipfile.ZipFile(io.BytesIO(data)) as archive:
            total = 0
            for info in archive.infolist():
                total += max(0, int(info.file_size))
                if total > limit:
                    raise ParseError(f"Word 文件解压后体积超过上限（{limit} 字节），无法解析")
    except ParseError:
        raise
    except Exception as exc:
        raise ParseError("Word 文件损坏或无法解析") from exc


def decode_utf8(data: bytes) -> str:
    try:
        return data.decode("utf-8-sig")
    except UnicodeDecodeError as exc:
        raise ParseError("文本文件不是 UTF-8 编码") from exc


def parse_text(text: str) -> list[dict]:
    cleaned = (text or "").replace("\r\n", "\n").replace("\r", "\n")
    _check_extracted_chars(len(cleaned))
    blocks: list[dict] = []
    for para in re.split(r"\n\s*\n", cleaned):
        para = para.strip()
        if para:
            blocks.append(
                {
                    "level": 0,
                    "heading": "",
                    "paragraph": para,
                    "page_no": None,
                    "section_path": "",
                }
            )
    if not blocks and cleaned.strip():
        blocks.append(
            {
                "level": 0,
                "heading": "",
                "paragraph": cleaned.strip(),
                "page_no": None,
                "section_path": "",
            }
        )
    return blocks


def parse_markdown(text: str) -> list[dict]:
    cleaned = (text or "").replace("\r\n", "\n").replace("\r", "\n")
    _check_extracted_chars(len(cleaned))
    blocks: list[dict] = []
    stack: list[tuple[int, str]] = []
    current_level = 0
    current_heading = ""
    buf: list[str] = []
    in_fence = False
    fence_marker = ""

    def flush() -> None:
        nonlocal buf
        if buf:
            paragraph = "\n".join(buf).strip()
            buf = []
            if paragraph:
                _append_block(
                    blocks, stack, current_level, current_heading, paragraph,
                    page_no=None,
                    section_path=" > ".join(t for _, t in stack) if stack else "",
                )

    for line in cleaned.split("\n"):
        stripped = line.strip()
        if stripped.startswith("```") or stripped.startswith("~~~"):
            marker = stripped[:3]
            if not in_fence:
                in_fence = True
                fence_marker = marker
            elif marker == fence_marker:
                in_fence = False
                fence_marker = ""
            buf.append(line)
            continue
        if in_fence:
            buf.append(line)
            continue
        match = _MD_HEADING.match(line)
        if match:
            flush()
            current_level = len(match.group(1))
            current_heading = match.group(2).strip()
            _push_heading(stack, current_level, current_heading)
            continue
        if not stripped:
            flush()
            continue
        buf.append(line.rstrip())
    flush()
    return blocks


def parse_docx(data: bytes) -> list[dict]:
    # 解析前先检查 zip 展开体积，防止压缩比极高的 DOCX（zip bomb）耗尽内存。
    _check_docx_expanded_size(data)
    try:
        from docx import Document
    except Exception as exc:  # pragma: no cover - 依赖缺失
        raise ParseError(f"未安装 python-docx（{exc}）") from exc
    try:
        document = Document(io.BytesIO(data))
    except Exception as exc:
        raise ParseError("Word 文件损坏或无法解析") from exc

    blocks: list[dict] = []
    stack: list[tuple[int, str]] = []
    current_level = 0
    current_heading = ""
    char_total = 0

    def add_paragraph(text: str) -> None:
        nonlocal current_level, current_heading, char_total
        text = (text or "").strip()
        if not text:
            return
        char_total += len(text)
        _check_extracted_chars(char_total)
        style_name = ""
        try:
            style_name = (item.style.name or "").strip()
        except Exception:
            style_name = ""
        match = _DOCX_HEADING.match(style_name)
        if match:
            current_level = int(match.group(1))
            current_heading = text
            _push_heading(stack, current_level, current_heading)
            return
        _append_block(
            blocks, stack, current_level, current_heading, text,
            page_no=None,
            section_path=" > ".join(t for _, t in stack) if stack else "",
        )

    try:
        items = list(document.iter_inner_content())
    except Exception:
        items = list(document.paragraphs)

    from docx.table import Table
    from docx.text.paragraph import Paragraph

    for item in items:
        if isinstance(item, Table):
            for row in item.rows:
                cells = [(cell.text or "").strip().replace("\n", " ") for cell in row.cells]
                line = " | ".join(cells).strip()
                if line.replace("|", "").strip():
                    char_total += len(line)
                    _check_extracted_chars(char_total)
                    _append_block(
                        blocks, stack, current_level, current_heading, line,
                        page_no=None,
                        section_path=" > ".join(t for _, t in stack) if stack else "",
                    )
        elif isinstance(item, Paragraph):
            add_paragraph(item.text)
        else:
            add_paragraph(getattr(item, "text", ""))
    return blocks


def parse_pdf_layout(
    pages: list[list[dict[str, Any]]],
    toc: list[Any] | None = None,
) -> list[dict]:
    """从已提取的版面行构造段落列表，便于无 PDF 依赖的单测。

    pages: 每页一个列表，元素 {"text": str, "size": float, "block": int?}
    toc: pymupdf get_toc() 形态 [[level, title, page], ...]
    """
    toc_by_page: dict[int, list[tuple[int, str]]] = {}
    for entry in toc or []:
        try:
            level = int(entry[0])
            title = str(entry[1]).strip()
            page = int(entry[2])
        except Exception:
            continue
        if title and page > 0:
            toc_by_page.setdefault(page, []).append((level, title))

    all_lines = []
    body_weights: dict[float, int] = {}
    for page_idx, lines in enumerate(pages, start=1):
        for line in lines or []:
            text = str(line.get("text") or "").strip()
            if not text:
                continue
            size = round(float(line.get("size") or 0.0), 1)
            all_lines.append((page_idx, float(line.get("size") or 0.0), text, line.get("block")))
            body_weights[size] = body_weights.get(size, 0) + len(text)
    total_chars = sum(len(text) for _, _, text, _ in all_lines)
    _check_extracted_chars(total_chars)
    if total_chars < _MIN_PDF_CHARS:
        raise ParseError("扫描件或文本过少，无法提取文字")

    body_size = max(body_weights.items(), key=lambda item: item[1])[0] if body_weights else 0.0
    has_toc = bool(toc_by_page)
    heading_sizes: list[float] = []
    for _, size, text, _ in all_lines:
        if len(text) <= 60 and size >= body_size * 1.2 + 1e-6 and abs(size - body_size) > 0.5:
            if round(size, 1) not in heading_sizes:
                heading_sizes.append(round(size, 1))
    heading_sizes.sort(reverse=True)
    size_level = {size: min(idx + 1, 6) for idx, size in enumerate(heading_sizes)}

    blocks: list[dict] = []
    stack: list[tuple[int, str]] = []
    current_level = 0
    current_heading = ""
    buf: list[str] = []
    buf_page: int | None = None
    last_page = None
    last_block = None

    def flush() -> None:
        nonlocal buf, buf_page
        if not buf:
            return
        paragraph = "".join(buf).strip()
        buf = []
        if paragraph:
            _append_block(
                blocks, stack, current_level, current_heading, paragraph,
                page_no=buf_page,
                section_path=" > ".join(t for _, t in stack) if stack else "",
            )
        buf_page = None

    for page_idx, lines in enumerate(pages, start=1):
        if last_page is not None and page_idx != last_page:
            flush()
            last_block = None
        if page_idx in toc_by_page:
            flush()
            for level, title in toc_by_page[page_idx]:
                while stack and stack[-1][0] >= level:
                    stack.pop()
                stack.append((level, title))
                current_level = level
                current_heading = title
        for line in lines or []:
            text = str(line.get("text") or "").strip()
            if not text:
                flush()
                last_block = None
                continue
            size = float(line.get("size") or 0.0)
            block_no = line.get("block")
            is_heading = False
            if not has_toc and len(text) <= 60 and size >= body_size * 1.2 + 1e-6 and abs(size - body_size) > 0.5:
                is_heading = True
            if is_heading:
                flush()
                level = size_level.get(round(size, 1), 1)
                while stack and stack[-1][0] >= level:
                    stack.pop()
                stack.append((level, text))
                current_level = level
                current_heading = text
                last_block = None
                continue
            if buf and (last_block is not None and block_no is not None and block_no != last_block):
                flush()
            if buf_page is None:
                buf_page = page_idx
            buf.append(text)
            last_block = block_no
        last_page = page_idx
        flush()
    flush()
    return blocks


def parse_pdf(data: bytes) -> list[dict]:
    try:
        import fitz  # pymupdf
    except Exception:
        try:
            import pymupdf as fitz  # type: ignore
        except Exception as exc:
            raise ParseError(f"未安装 PDF 解析库 pymupdf（{exc}）") from exc
    try:
        document = fitz.open(stream=data, filetype="pdf")
    except Exception as exc:
        raise ParseError("PDF 文件损坏或无法解析") from exc
    try:
        if getattr(document, "needs_pass", False):
            raise ParseError("PDF 已加密，无法解析")
        _check_pdf_page_count(int(getattr(document, "page_count", 0) or 0))
        try:
            toc = document.get_toc(simple=True) or []
        except Exception:
            toc = []
        pages: list[list[dict]] = []
        extracted_chars = 0
        for page in document:
            try:
                info = page.get_text("dict") or {}
            except Exception:
                info = {}
            lines: list[dict] = []
            for block_no, block in enumerate(info.get("blocks", []) or []):
                if block.get("type") not in (0, None):
                    continue
                for line in block.get("lines", []) or []:
                    spans = line.get("spans", []) or []
                    text = "".join(str(span.get("text") or "") for span in spans).strip()
                    if not text:
                        continue
                    size = max((float(span.get("size") or 0.0) for span in spans), default=0.0)
                    lines.append({"text": text, "size": size, "block": block_no})
            if not lines:
                # 退化兼容：某些 PDF 只能按纯文本取出
                try:
                    plain = page.get_text("text") or ""
                except Exception:
                    plain = ""
                for idx, raw_line in enumerate(str(plain).splitlines()):
                    if raw_line.strip():
                        lines.append({"text": raw_line.strip(), "size": 0.0, "block": idx})
            extracted_chars += sum(len(line["text"]) for line in lines)
            _check_extracted_chars(extracted_chars)
            pages.append(lines)
        return parse_pdf_layout(pages, toc)
    finally:
        try:
            document.close()
        except Exception:
            pass


def dispatch_parse(
    file_type: str,
    *,
    data: bytes | None = None,
    content: str | None = None,
    fmt: str | None = None,
) -> tuple[list[dict], str]:
    """按文档类型解析；返回 (blocks, full_text)。"""
    kind = (file_type or "").strip().upper()
    if kind in ("TEXT", ""):
        text = content or ""
        if (fmt or "text").strip().lower() == "markdown":
            blocks = parse_markdown(text)
        else:
            blocks = parse_text(text)
        return blocks, blocks_full_text(blocks)
    if kind == "MD":
        blocks = parse_markdown(decode_utf8(data or b""))
        return blocks, blocks_full_text(blocks)
    if kind == "TXT":
        blocks = parse_text(decode_utf8(data or b""))
        return blocks, blocks_full_text(blocks)
    if kind == "DOCX":
        blocks = parse_docx(data or b"")
        return blocks, blocks_full_text(blocks)
    if kind == "PDF":
        blocks = parse_pdf(data or b"")
        return blocks, blocks_full_text(blocks)
    raise ParseError(f"不支持的文件类型：{file_type}")
