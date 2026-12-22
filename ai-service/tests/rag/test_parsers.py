import io

import pytest
from docx import Document

from app.core.config import settings
from app.rag.errors import ParseError
from app.rag.ingest import parsers
from app.rag.ingest.parsers import (
    dispatch_parse,
    parse_docx,
    parse_markdown,
    parse_pdf_layout,
    parse_text,
    blocks_full_text,
)


def test_markdown标题层级与代码块():
    md = (
        "# 押金与退还规则\n\n"
        "总则段落。\n\n"
        "## 三、退还时限\n\n"
        "还车验收通过后 3 个工作日内原路退回。\n\n"
        "```python\n# 不是标题\nprint(1)\n```\n"
    )
    blocks = parse_markdown(md)
    bodies = [b for b in blocks if b["paragraph"]]
    target = next(b for b in bodies if "3 个工作日" in b["paragraph"])
    assert target["level"] == 2
    assert target["heading"] == "三、退还时限"
    assert target["section_path"] == "押金与退还规则 > 三、退还时限"
    code = next(b for b in bodies if "print(1)" in b["paragraph"])
    assert code["heading"] == "三、退还时限"
    assert not any(b["heading"] == "不是标题" for b in blocks)


def test_text按段落拆分():
    blocks = parse_text("第一段。\n\n第二段。\n")
    assert [b["paragraph"] for b in blocks] == ["第一段。", "第二段。"]
    assert blocks[0]["level"] == 0 and blocks[0]["section_path"] == ""


def test_docx段落标题与表格顺序():
    doc = Document()
    doc.add_heading("押金规则", level=1)
    doc.add_paragraph("总则说明。")
    doc.add_heading("退还时限", level=2)
    doc.add_paragraph("3 个工作日内退回。")
    table = doc.add_table(rows=2, cols=2)
    table.cell(0, 0).text = "车型"
    table.cell(0, 1).text = "押金"
    table.cell(1, 0).text = "SUV"
    table.cell(1, 1).text = "3000 元"
    buf = io.BytesIO()
    doc.save(buf)
    blocks = parse_docx(buf.getvalue())
    texts = [b["paragraph"] for b in blocks]
    assert "总则说明。" in texts
    assert "3 个工作日内退回。" in texts
    assert "车型 | 押金" in texts
    assert "SUV | 3000 元" in texts
    target = next(b for b in blocks if b["paragraph"] == "3 个工作日内退回。")
    assert target["section_path"] == "押金规则 > 退还时限"
    row = next(b for b in blocks if "SUV" in b["paragraph"])
    assert row["section_path"] == "押金规则 > 退还时限"


def test_pdf版面启发式标题与页码():
    pages = [
        [
            {"text": "押金规则", "size": 20, "block": 0},
            {"text": "这是正文内容，介绍租车押金的基本规则和适用范围。", "size": 11, "block": 1},
            {"text": "退还时限", "size": 15, "block": 2},
            {"text": "还车验收通过后三个工作日内原路退回押金。", "size": 11, "block": 3},
        ]
    ]
    blocks = parse_pdf_layout(pages)
    target = next(b for b in blocks if "原路退回" in b["paragraph"])
    assert target["section_path"] == "押金规则 > 退还时限"
    assert target["page_no"] == 1
    assert target["heading"] == "退还时限"


def test_pdf使用书签标题():
    pages = [
        [
            {"text": "这是正文内容，介绍租车押金的基本规则和适用范围。", "size": 11, "block": 0},
            {"text": "还车验收通过后三个工作日内原路退回押金。", "size": 11, "block": 1},
        ]
    ]
    toc = [[1, "押金与退还规则", 1], [2, "三、退还时限", 1]]
    blocks = parse_pdf_layout(pages, toc)
    target = next(b for b in blocks if "原路退回" in b["paragraph"])
    assert target["section_path"] == "押金与退还规则 > 三、退还时限"
    assert target["page_no"] == 1


def test_扫描件PDF文本过少判为失败():
    with pytest.raises(ParseError) as exc:
        parse_pdf_layout([[{"text": "第 1 页", "size": 12, "block": 0}]])
    assert "扫描件" in str(exc.value)


def test_dispatch解析与非法UTF8():
    blocks, full = dispatch_parse("TEXT", content="## 标题\n正文内容", fmt="markdown")
    assert blocks[0]["heading"] == "标题"
    assert "正文内容" in full
    with pytest.raises(ParseError) as exc:
        dispatch_parse("TXT", data=b"\xff\xfe\x00bad")
    assert "UTF-8" in str(exc.value)
    blocks, full = dispatch_parse("TXT", data="纯文本内容".encode("utf-8"))
    assert blocks[0]["paragraph"] == "纯文本内容"
    with pytest.raises(ParseError):
        dispatch_parse("DOC", data=b"old")


def test_文本与markdown提取字数超限(monkeypatch):
    monkeypatch.setattr(settings, "kb_max_extracted_chars", 10)
    with pytest.raises(ParseError) as exc:
        parse_text("这是一段超过十个字的文本内容")
    assert "上限" in str(exc.value)
    with pytest.raises(ParseError):
        parse_markdown("# 标题\n这是一段超过十个字的文本内容")


def test_docx累计提取字数超限(monkeypatch):
    doc = Document()
    for _ in range(5):
        doc.add_paragraph("1234567890")
    buf = io.BytesIO()
    doc.save(buf)
    monkeypatch.setattr(settings, "kb_max_extracted_chars", 20)
    with pytest.raises(ParseError) as exc:
        parse_docx(buf.getvalue())
    assert "上限" in str(exc.value)


def test_docx解压体积超限(monkeypatch):
    doc = Document()
    doc.add_paragraph("测试内容")
    buf = io.BytesIO()
    doc.save(buf)
    monkeypatch.setattr(settings, "kb_docx_max_expanded_bytes", 10)
    with pytest.raises(ParseError) as exc:
        parse_docx(buf.getvalue())
    assert "解压后体积超过上限" in str(exc.value)


def test_pdf页数与版面提取字数上限(monkeypatch):
    monkeypatch.setattr(settings, "kb_pdf_max_pages", 1)
    parsers._check_pdf_page_count(1)
    with pytest.raises(ParseError) as exc:
        parsers._check_pdf_page_count(2)
    assert "页数超过上限" in str(exc.value)
    monkeypatch.setattr(settings, "kb_max_extracted_chars", 10)
    pages = [[{"text": "这是一段明显超过十个字的正文内容", "size": 12, "block": 0}]]
    with pytest.raises(ParseError) as exc2:
        parse_pdf_layout(pages)
    assert "上限" in str(exc2.value)
