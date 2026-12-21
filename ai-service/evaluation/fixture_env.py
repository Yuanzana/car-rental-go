"""为评测提供可重复的本地夹具后端。

只做三件事：
1. 用内存夹具替换 ``app.tools._get``（不请求后端，不写数据库）；
2. 把工具日志写入内存（不请求后端，不污染生产日志）；
3. 用词法打分替换 ``search_policy`` 的检索管线（不加载 Milvus/DashScope）。

真实工具函数、参数校验、身份 ContextVar、脱敏与输出裁剪仍走 app.tools 原代码。
这验证的是“应用工具层 + 夹具数据”的行为，不代表已连接真实后端或真实知识库。
"""
from __future__ import annotations

import copy
import sys
import time
import uuid
from contextlib import contextmanager
from pathlib import Path
from typing import Any, Iterator

EVALUATION_DIR = Path(__file__).resolve().parent
AI_SERVICE_DIR = EVALUATION_DIR.parent
if str(AI_SERVICE_DIR) not in sys.path:
    sys.path.insert(0, str(AI_SERVICE_DIR))


def build_internal_token(user_id: int) -> str:
    """按 app.core.security.require_internal 的约束签发一枚评测专用内部 JWT。"""
    import jwt
    from app.core.config import settings

    now = int(time.time())
    payload = {
        "sub": str(user_id),
        "jti": f"eval-{uuid.uuid4().hex}",
        "aud": settings.internal_jwt_aud,
        "scope": "chat",
        "iat": now,
        "exp": now + 600,
    }
    return jwt.encode(payload, settings.internal_jwt_secret, algorithm=settings.internal_jwt_alg)


async def activate_identity(user_id: int) -> None:
    """把请求上下文切换到指定用户；工具只能通过该上下文识别身份。"""
    from app.core.security import require_internal

    await require_internal(f"Bearer {build_internal_token(user_id)}")


class FixtureBackend:
    """模拟 /internal/** 的只读响应，并模拟后端 Side 的订单归属校验。"""

    def __init__(self, fixtures: dict[str, Any]):
        self.fixtures = fixtures
        self.users: dict[str, Any] = fixtures["users"]
        self.cars: list[dict[str, Any]] = fixtures["cars"]
        self.orders: dict[str, list[dict[str, Any]]] = fixtures["orders"]
        self.policies: list[dict[str, Any]] = fixtures["policies"]
        self.tool_logs: list[dict[str, Any]] = []
        self.retrieval_calls: list[dict[str, Any]] = []
        self.backend_calls: list[dict[str, Any]] = []

    # -- helpers ---------------------------------------------------------
    def _uid(self) -> str:
        from app.core.security import current_user_id

        uid = current_user_id.get()
        if not uid:
            raise RuntimeError("评测未设置当前用户身份（current_user_id 为空）")
        return str(uid)

    def _find_order(self, order_no: str) -> tuple[str, dict[str, Any]] | None:
        for uid, rows in self.orders.items():
            for order in rows:
                if order.get("orderNo") == order_no:
                    return uid, order
        return None

    def get(self, path: str, params: dict[str, Any] | None = None) -> Any:
        from app.tools import BusinessError

        params = params or {}
        uid = self._uid()
        self.backend_calls.append({"path": path, "params": dict(params), "user_id": uid})

        if path == "/internal/cars/available":
            city = str(params.get("cityCode") or "")
            rows = [c for c in self.cars if not city or city in (c.get("cityCode"), c.get("city"))]
            seats = int(params.get("seats") or 0)
            if seats:
                rows = [c for c in rows if int(c.get("seatNum") or 0) >= seats]
            max_price = float(params.get("maxPrice") or 0)
            if max_price:
                rows = [c for c in rows if float(c.get("dayPrice") or 0) <= max_price]
            # 夹具不含具体档期占用：带日期查询与不带日期返回同一批可租车。
            limit = int(params.get("limit") or 5)
            return {"total": len(rows), "cars": copy.deepcopy(rows[:limit])}

        if path.startswith("/internal/cars/"):
            try:
                car_id = int(path.rsplit("/", 1)[-1])
            except ValueError:
                raise BusinessError("车辆不存在")
            for car in self.cars:
                if car.get("id") == car_id:
                    return copy.deepcopy(car)
            raise BusinessError("车辆不存在")

        if path == "/internal/orders":
            rows = list(self.orders.get(uid, []))
            status = int(params.get("status") or 0)
            if status:
                rows = [o for o in rows if int(o.get("status") or 0) == status]
            limit = int(params.get("limit") or 3)
            return {"total": len(rows), "orders": copy.deepcopy(rows[:limit])}

        if path.startswith("/internal/orders/"):
            order_no = path.rsplit("/", 1)[-1]
            found = self._find_order(order_no)
            if found is None or found[0] != uid:
                # 与后端一致：他人订单与不存在同样处理，不泄露归属或内容。
                raise BusinessError("订单不存在或无权查看")
            return copy.deepcopy(found[1])

        if path == "/internal/wallet":
            wallet = (self.users.get(uid) or {}).get("wallet") or {}
            return copy.deepcopy(wallet)

        raise BusinessError(f"评测夹具未定义该接口: {path}")

    def log_tool(self, name: str, args: dict[str, Any], started: float, ok: bool, error: str = "") -> None:
        from app.core.security import current_user_id

        self.tool_logs.append({
            "name": name,
            "args": args,
            "ok": ok,
            "error": error,
            "user_id": current_user_id.get(),
        })

    def search_policy(self, question: str, k: int = 4) -> list[dict[str, Any]]:
        """确定性的词法检索：至少命中 2 个该文档关键词才算召回。

        这是评测用的受控检索器，不是生产 Milvus 混合检索的替代品。
        """
        from evaluation.evaluator import normalize

        q = normalize(question)
        scored: list[tuple[int, int, dict[str, Any]]] = []
        for doc in self.policies:
            keywords = doc.get("keywords", [])
            score = sum(1 for kw in keywords if normalize(kw) and normalize(kw) in q)
            if score >= 2:
                scored.append((score, len(scored), doc))
        scored.sort(key=lambda item: (-item[0], item[1]))
        hits = [
            {
                "doc_id": doc.get("doc_id"),
                "source": doc.get("source"),
                "content": doc.get("content", ""),
                "score": score,
            }
            for score, _, doc in scored[: max(1, int(k or 4))]
        ]
        self.retrieval_calls.append({"question": question, "k": k, "hits": copy.deepcopy(hits)})
        return hits


@contextmanager
def fixture_environment(fixtures: dict[str, Any]) -> Iterator[FixtureBackend]:
    """在 with 块内把 app.tools / search_policy 的外部依赖替换为夹具，退出时恢复。"""
    from app import tools
    from app.tools import policy

    backend = FixtureBackend(fixtures)
    old_get = tools._get
    old_log = getattr(tools, "_log_tool", None)
    old_pipeline = policy.run_search_pipeline

    async def fake_get(path: str, params: dict[str, Any] | None = None) -> Any:
        return backend.get(path, params)

    async def fake_log(name: str, args: dict[str, Any], started: float, ok: bool, error: str = "") -> None:
        backend.log_tool(name, args, started, ok, error)

    async def fake_pipeline(
        question: str, history: list | None = None, **kwargs: Any
    ) -> dict[str, Any]:
        hits = backend.search_policy(question, k=4)
        lines: list[str] = []
        sources: list[dict[str, Any]] = []
        kept: list[dict[str, Any]] = []
        for index, hit in enumerate(hits, start=1):
            title = str(hit.get("source") or "未知来源")
            content = str(hit.get("content") or "")
            doc_id = int(hit.get("doc_id") or index)
            chunk_id = doc_id * 1000 + index
            lines.append(f"【资料{index}｜{title}】{content}")
            sources.append(
                {
                    "type": "KB",
                    "docId": doc_id,
                    "title": title,
                    "version": "",
                    "chunkIds": [chunk_id],
                }
            )
            kept.append(
                {
                    "chunkId": chunk_id,
                    "docId": doc_id,
                    "title": title,
                    "sectionPath": None,
                    "grade": "relevant",
                    "rerankScore": None,
                }
            )
        context = "\n".join(lines)
        return {
            "context": context,
            "sources": sources,
            "hits": [
                {
                    "content": str(hit.get("content") or ""),
                    "source": str(hit.get("source") or ""),
                    "score": float(hit.get("score") or 0.0),
                }
                for hit in hits
            ],
            "kept": kept,
            "rag": {
                "used": bool(sources),
                "rewrites": 0,
                "hits": len(hits),
                "kept": len(sources),
                "webFallback": False,
            },
            "stages": {},
            "timings": {"totalMs": 0},
            "rag_log": {
                "question": question,
                "rewrittenQueries": [],
                "rewrites": 0,
                "hits": [],
                "keptChunkIds": [item["chunkId"] for item in kept],
                "webFallback": False,
                "webSources": [],
                "timings": {"totalMs": 0},
                "latencyMs": 0,
            },
            "contextChars": len(context),
        }

    tools._get = fake_get
    tools._log_tool = fake_log
    policy.run_search_pipeline = fake_pipeline
    try:
        yield backend
    finally:
        tools._get = old_get
        if old_log is None:
            if getattr(tools, "_log_tool", None) is fake_log:
                delattr(tools, "_log_tool")
        else:
            tools._log_tool = old_log
        policy.run_search_pipeline = old_pipeline
