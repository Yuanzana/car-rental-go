import asyncio
import math
from pathlib import Path

from app.rag.evaluate import compute_metrics, load_dataset, run_evaluation


def test_评测数据集30条且字段完整():
    path = Path(__file__).resolve().parents[2] / "evaluation" / "retrieval_dataset.json"
    cases = load_dataset(path)
    assert len(cases) == 30
    categories = set()
    for case in cases:
        assert case["question"]
        assert case["expectedDocIds"]
        assert all(isinstance(x, int) and x > 0 for x in case["expectedDocIds"])
        assert isinstance(case["keywords"], list) and case["keywords"]
        categories.update(case["expectedDocIds"])
    assert categories == {1, 2, 3, 4, 5, 6, 7}


def test_指标计算_全部命中():
    cases = [{"question": "q1", "expectedDocIds": [1]}, {"question": "q2", "expectedDocIds": [2]}]
    result = compute_metrics(cases, [[1, 2], [2, 1]], top_k=2, elapsed_ms=10)
    assert result["cases"] == 2
    assert result["hitAtK"] == 1.0
    assert result["mrr"] == 1.0
    assert result["ndcgAtK"] == 1.0
    assert result["failures"] == []
    assert result["elapsedMs"] == 10


def test_指标计算_MRR与nDCG与失败列表():
    cases = [{"question": "q1", "expectedDocIds": [1, 2]}, {"question": "q2", "expectedDocIds": [9]}]
    ranked = [[3, 1, 2], [5, 6, 7]]
    result = compute_metrics(cases, ranked, top_k=3)
    assert result["cases"] == 2
    assert result["hitAtK"] == 0.5
    assert abs(result["mrr"] - 0.25) < 1e-4
    dcg = 1 / math.log2(3) + 1 / math.log2(4)
    idcg = 1 / math.log2(2) + 1 / math.log2(3)
    assert abs(result["ndcgAtK"] - round((dcg / idcg) / 2, 4)) < 1e-4
    assert result["failures"] == [
        {"question": "q2", "expectedDocIds": [9], "topDocIds": [5, 6, 7]}
    ]


def test_run_evaluation使用注入的检索函数():
    async def fake_run(question):
        if "押金" in question:
            return {"kept": [{"chunkId": 1, "docId": 1, "grade": "relevant"}]}
        return {"kept": []}

    result = asyncio.run(run_evaluation(5, run_fn=fake_run))
    assert result["cases"] == 30
    assert 0 < result["hitAtK"] < 1
    assert isinstance(result["failures"], list)
    assert result["elapsedMs"] >= 0
