"""检索评测：Hit@K、MRR、nDCG@K（只跑检索管线，不生成回答）。"""
import json
import logging
import math
import time
from pathlib import Path

from app.rag.errors import RagUnavailable
from app.rag.pipeline import run_search_pipeline

log = logging.getLogger(__name__)

SERVICE_ROOT = Path(__file__).resolve().parents[2]
DEFAULT_DATASET_PATH = SERVICE_ROOT / "evaluation" / "retrieval_dataset.json"


def load_dataset(path: str | Path | None = None) -> list[dict]:
    dataset_path = Path(path) if path else DEFAULT_DATASET_PATH
    try:
        data = json.loads(dataset_path.read_text(encoding="utf-8"))
    except FileNotFoundError as exc:
        raise RagUnavailable(f"评测集不存在：{dataset_path}") from exc
    except Exception as exc:
        raise RagUnavailable(f"评测集读取失败：{exc}") from exc
    if not isinstance(data, list):
        raise RagUnavailable("评测集格式不正确")
    cases = []
    for item in data:
        if not isinstance(item, dict):
            continue
        question = str(item.get("question") or "").strip()
        expected = []
        for value in item.get("expectedDocIds") or []:
            try:
                expected.append(int(value))
            except (TypeError, ValueError):
                continue
        if question and expected:
            cases.append(
                {
                    "question": question,
                    "expectedDocIds": expected,
                    "keywords": list(item.get("keywords") or []),
                }
            )
    return cases


def compute_metrics(
    cases: list[dict],
    ranked_doc_ids: list[list[int]],
    top_k: int,
    elapsed_ms: int = 0,
) -> dict:
    k = max(1, int(top_k))
    total = len(cases)
    if total == 0:
        return {
            "cases": 0,
            "hitAtK": 0.0,
            "mrr": 0.0,
            "ndcgAtK": 0.0,
            "failures": [],
            "elapsedMs": int(elapsed_ms),
        }
    hit_sum = 0.0
    mrr_sum = 0.0
    ndcg_sum = 0.0
    failures = []
    for idx, case in enumerate(cases):
        expected = [int(x) for x in (case.get("expectedDocIds") or [])]
        expected_set = set(expected)
        ranked = [int(x) for x in ((ranked_doc_ids[idx] if idx < len(ranked_doc_ids) else []) or [])][:k]
        hit = any(doc in expected_set for doc in ranked)
        if hit:
            hit_sum += 1.0
        else:
            failures.append(
                {
                    "question": case.get("question") or "",
                    "expectedDocIds": expected,
                    "topDocIds": ranked,
                }
            )
        reciprocal = 0.0
        for rank, doc in enumerate(ranked, start=1):
            if doc in expected_set:
                reciprocal = 1.0 / rank
                break
        mrr_sum += reciprocal
        dcg = 0.0
        for rank, doc in enumerate(ranked, start=1):
            if doc in expected_set:
                dcg += 1.0 / math.log2(rank + 1)
        ideal_count = min(k, len(expected_set))
        idcg = sum(1.0 / math.log2(rank + 1) for rank in range(1, ideal_count + 1))
        ndcg_sum += (dcg / idcg) if idcg > 0 else 0.0
    return {
        "cases": total,
        "hitAtK": round(hit_sum / total, 4),
        "mrr": round(mrr_sum / total, 4),
        "ndcgAtK": round(ndcg_sum / total, 4),
        "failures": failures,
        "elapsedMs": int(elapsed_ms),
    }


async def run_evaluation(
    top_k: int = 5,
    *,
    run_fn=None,
    dataset_path: str | Path | None = None,
    allow_web: bool = False,
) -> dict:
    cases = load_dataset(dataset_path)
    started = time.perf_counter()
    ranked_lists: list[list[int]] = []
    for case in cases:
        if run_fn is not None:
            result = await run_fn(case["question"])
        else:
            result = await run_search_pipeline(case["question"], allow_web=allow_web)
        doc_ids = []
        for item in result.get("kept") or []:
            try:
                doc_ids.append(int(item.get("docId") or 0))
            except (TypeError, ValueError):
                continue
        ranked_lists.append(doc_ids)
    elapsed_ms = int((time.perf_counter() - started) * 1000)
    return compute_metrics(cases, ranked_lists, top_k, elapsed_ms)
