"""网页抓取：SSRF 防护、重定向与内容类型限制、限长限时、HTML 转纯文本并清洗。"""
import asyncio
import ipaddress
import logging
import re
import socket
from html.parser import HTMLParser
from urllib.parse import urljoin, urlparse

import httpx

from app.core.config import settings
from app.tools.sanitize import _untrusted_text

log = logging.getLogger(__name__)

_ALLOWED_CONTENT_TYPES = ("text/html", "text/plain")
_MAX_REDIRECTS = 2


class _TextExtractor(HTMLParser):
    def __init__(self):
        super().__init__(convert_charrefs=True)
        self.parts: list[str] = []
        self._skip_depth = 0

    def handle_starttag(self, tag, attrs):
        if tag.lower() in ("script", "style", "noscript"):
            self._skip_depth += 1
        elif tag.lower() in ("p", "br", "div", "li", "tr", "h1", "h2", "h3", "h4", "h5", "h6", "section"):
            self.parts.append("\n")

    def handle_endtag(self, tag):
        if tag.lower() in ("script", "style", "noscript") and self._skip_depth > 0:
            self._skip_depth -= 1
        elif tag.lower() in ("p", "div", "li", "tr", "h1", "h2", "h3", "h4", "h5", "h6", "section"):
            self.parts.append("\n")

    def handle_data(self, data):
        if self._skip_depth == 0:
            self.parts.append(data)


def html_to_text(html: str) -> str:
    if not html:
        return ""
    try:
        from selectolax.parser import HTMLParser as SelectolaxParser

        tree = SelectolaxParser(html)
        for node in tree.css("script,style,noscript"):
            node.decompose()
        text = tree.body.text(separator="\n") if tree.body else tree.root.text(separator="\n")
    except Exception:
        parser = _TextExtractor()
        try:
            parser.feed(html)
            parser.close()
        except Exception:
            text = re.sub(r"<[^>]+>", "\n", html)
        else:
            text = "".join(parser.parts)
    text = re.sub(r"[ \t\u3000]+", " ", text)
    text = re.sub(r"\n\s*\n+", "\n", text)
    return text.strip()


def sanitize_web_text(text: str) -> str:
    """按段落清洗不可信网页正文，保留段落分隔。"""
    if not text:
        return ""
    lines = [line.strip() for line in text.splitlines() if line.strip()]
    cleaned = [_untrusted_text(line) for line in lines]
    return "\n".join(line for line in cleaned if line)


def clean_html(html: str) -> str:
    return sanitize_web_text(html_to_text(html))


def _is_public_ip(value: str) -> bool:
    try:
        ip = ipaddress.ip_address(value)
    except ValueError:
        return False
    if isinstance(ip, ipaddress.IPv6Address) and ip.ipv4_mapped is not None:
        ip = ip.ipv4_mapped
    return not (
        ip.is_private
        or ip.is_loopback
        or ip.is_link_local
        or ip.is_multicast
        or ip.is_reserved
        or ip.is_unspecified
        or str(ip) == "169.254.169.254"
    )


def validate_url(url: str) -> str | None:
    """同步校验 URL 形态（scheme/host）。返回错误原因或 None。"""
    try:
        parsed = urlparse(url)
    except Exception:
        return "URL 格式不正确"
    if parsed.scheme not in ("http", "https"):
        return "只允许 http / https"
    if not parsed.hostname:
        return "URL 缺少主机名"
    if parsed.hostname.lower() in ("localhost", "localhost.localdomain"):
        return "拒绝抓取本机地址"
    try:
        ipaddress.ip_address(parsed.hostname)
    except ValueError:
        return None
    if not _is_public_ip(parsed.hostname):
        return "拒绝抓取内网或回环地址"
    return None


def _resolve_host(host: str) -> list[str]:
    infos = socket.getaddrinfo(host, None)
    return [str(info[4][0]) for info in infos]


async def validate_url_resolved(url: str) -> str | None:
    err = validate_url(url)
    if err:
        return err
    host = urlparse(url).hostname or ""
    try:
        ipaddress.ip_address(host)
        return None
    except ValueError:
        pass
    try:
        addresses = await asyncio.to_thread(_resolve_host, host)
    except Exception:
        return "域名解析失败"
    if not addresses:
        return "域名解析失败"
    for addr in addresses:
        if not _is_public_ip(addr):
            return "拒绝抓取内网、回环或链路本地地址"
    return None


async def fetch_url(
    url: str,
    timeout: float | None = None,
    max_bytes: int | None = None,
) -> tuple[str | None, str | None]:
    """抓取网页正文（已清洗）。返回 (content, error)。"""
    timeout = settings.web_fetch_timeout_seconds if timeout is None else timeout
    max_bytes = settings.web_fetch_max_bytes if max_bytes is None else max_bytes
    current = url
    try:
        async with httpx.AsyncClient(
            timeout=timeout, follow_redirects=False, headers={"User-Agent": "car-rental-ai/1.0"}
        ) as client:
            for _ in range(_MAX_REDIRECTS + 1):
                err = await validate_url_resolved(current)
                if err:
                    return None, err
                async with client.stream("GET", current) as resp:
                    if resp.status_code in (301, 302, 303, 307, 308):
                        location = resp.headers.get("location")
                        if not location:
                            return None, "重定向缺少地址"
                        current = urljoin(current, location)
                        continue
                    if resp.status_code >= 400:
                        return None, f"HTTP {resp.status_code}"
                    content_type = (resp.headers.get("content-type") or "").lower()
                    if not any(content_type.startswith(t) for t in _ALLOWED_CONTENT_TYPES):
                        return None, "只接受 HTML 或纯文本页面"
                    chunks: list[bytes] = []
                    total = 0
                    async for chunk in resp.aiter_bytes():
                        if not chunk:
                            continue
                        remaining = max_bytes - total
                        if remaining <= 0:
                            break
                        chunks.append(chunk[:remaining])
                        total += len(chunk[:remaining])
                        if total >= max_bytes:
                            break
                    raw = b"".join(chunks)
                charset = "utf-8"
                match = re.search(r"charset=([\w-]+)", content_type)
                if match:
                    charset = match.group(1)
                try:
                    text = raw.decode(charset, errors="replace")
                except LookupError:
                    text = raw.decode("utf-8", errors="replace")
                if "html" in content_type:
                    return clean_html(text), None
                return sanitize_web_text(text), None
            return None, "重定向次数过多"
    except httpx.TimeoutException:
        return None, "抓取超时"
    except Exception as exc:
        log.debug("网页抓取失败 %s: %s", url, exc)
        return None, "抓取失败"


async def enrich_web_result(result):
    """抓取单条搜索结果正文，失败时保留摘要。"""
    content, err = await fetch_url(result.url)
    if content:
        result.content = content
    return result
