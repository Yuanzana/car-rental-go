"""网页抓取：SSRF 防护（解析并校验公网 IP 后直接连接该 IP，Host/SNI 保持原域名）、重定向与内容类型限制、限长限时、HTML 转纯文本并清洗。"""
import asyncio
import ipaddress
import logging
import re
import socket
from html.parser import HTMLParser
from urllib.parse import urljoin, urlparse, urlsplit, urlunsplit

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
    if not ip.is_global:
        return False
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
        parsed.port
    except ValueError:
        return "URL 格式不正确"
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


async def _resolve_public_ips(url: str) -> tuple[list[str], str | None]:
    """解析并校验主机：返回（IPv4 优先的已校验公网 IP 列表, 错误原因）。

    每一跳只在这里解析一次，随后直接连接返回的 IP（Host 头与 TLS SNI 仍使用原域名），
    不让 HTTP 客户端二次解析域名，从而消除 DNS Rebinding 的 TOCTOU 窗口。
    """
    err = validate_url(url)
    if err:
        return [], err
    host = urlparse(url).hostname or ""
    try:
        ipaddress.ip_address(host)
        return [host], None
    except ValueError:
        pass
    try:
        addresses = await asyncio.to_thread(_resolve_host, host)
    except Exception:
        return [], "域名解析失败"
    if not addresses:
        return [], "域名解析失败"
    public_ips: list[str] = []
    for addr in addresses:
        if not _is_public_ip(addr):
            return [], "拒绝抓取内网、回环或链路本地地址"
        if addr not in public_ips:
            public_ips.append(addr)
    public_ips.sort(key=lambda addr: ipaddress.ip_address(addr).version)
    return public_ips, None


async def validate_url_resolved(url: str) -> str | None:
    _, err = await _resolve_public_ips(url)
    return err


def _pinned_request_target(url: str, ip: str) -> tuple[str, dict[str, str], dict[str, str]]:
    """构造直连已校验 IP 的请求目标；Host 头与 TLS SNI 保持原域名以通过证书校验。"""
    parsed = urlsplit(url)
    scheme = parsed.scheme.lower()
    host = parsed.hostname or ""
    ascii_host = host.encode("idna").decode("ascii") if not host.isascii() else host
    port = parsed.port
    ip_host = f"[{ip}]" if ":" in ip else ip
    connect_netloc = f"{ip_host}:{port}" if port is not None else ip_host
    connect_url = urlunsplit((scheme, connect_netloc, parsed.path or "/", parsed.query, ""))
    header_host = f"[{ascii_host}]" if ":" in ascii_host else ascii_host
    if port is not None:
        header_host = f"{header_host}:{port}"
    headers = {"User-Agent": "car-rental-ai/1.0", "Host": header_host}
    extensions = {"sni_hostname": ascii_host} if scheme == "https" else {}
    return connect_url, headers, extensions


async def fetch_url(
    url: str,
    timeout: float | None = None,
    max_bytes: int | None = None,
    transport: httpx.AsyncBaseTransport | None = None,
) -> tuple[str | None, str | None]:
    """抓取网页正文（已清洗）。返回 (content, error)。

    每一跳先解析主机并校验全部解析结果为公网地址，再直接连接这些已校验 IP；
    请求的 Host 与 TLS SNI 保持原域名，避免 HTTP 客户端二次解析触发 DNS Rebinding。
    transport 仅用于测试注入（生产使用默认网络传输）。
    """
    timeout = settings.web_fetch_timeout_seconds if timeout is None else timeout
    max_bytes = settings.web_fetch_max_bytes if max_bytes is None else max_bytes
    current = url
    try:
        async with httpx.AsyncClient(
            timeout=timeout,
            follow_redirects=False,
            transport=transport,
            headers={"User-Agent": "car-rental-ai/1.0"},
        ) as client:
            for _ in range(_MAX_REDIRECTS + 1):
                ips, err = await _resolve_public_ips(current)
                if err:
                    return None, err
                resp = None
                last_exc: Exception | None = None
                for ip in ips:
                    target, headers, extensions = _pinned_request_target(current, ip)
                    request = client.build_request(
                        "GET", target, headers=headers, extensions=extensions
                    )
                    try:
                        resp = await client.send(request, stream=True)
                        break
                    except httpx.TransportError as exc:
                        last_exc = exc
                if resp is None:
                    raise last_exc or httpx.ConnectError("连接失败")
                try:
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
                finally:
                    await resp.aclose()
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
