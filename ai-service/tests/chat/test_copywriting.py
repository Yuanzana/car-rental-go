import time

from fastapi.testclient import TestClient

from app.core.runtime import state
from app.llm.scripted import ScriptedChatModel
from app.main import app
from support import internal_token, reset_sse_exit_event


def test_文案_无模型时使用模板并标降级():
    reset_sse_exit_event()
    with TestClient(app) as client:
        state["model"] = None
        resp = client.post(
            "/v1/copywriting/car",
            json={"title": "比亚迪 宋PLUS", "category": 4, "seatNum": 5, "energy": 2, "dayPrice": 259.00, "tags": "省油"},
            headers={"Authorization": f"Bearer {internal_token(scope='copywriting')}"},
        )
    assert resp.status_code == 200
    body = resp.json()
    assert body["degraded"] is True
    assert body["text"].startswith("比亚迪 宋PLUS，SUV5 座 纯电车型，日租金 ¥259.00 起。省油")


def test_文案_有模型时返回模型文本():
    reset_sse_exit_event()
    with TestClient(app) as client:
        from langchain_core.messages import AIMessage

        state["model"] = ScriptedChatModel(script=[AIMessage("这是一段车辆文案。")])
        resp = client.post(
            "/v1/copywriting/car",
            json={"title": "丰田 赛那", "dayPrice": 469},
            headers={"Authorization": f"Bearer {internal_token(scope='copywriting')}"},
        )
    assert resp.status_code == 200
    assert resp.json() == {"text": "这是一段车辆文案。"}


def test_文案_模型失败时回退模板():
    reset_sse_exit_event()
    with TestClient(app) as client:
        state["model"] = ScriptedChatModel(script=[RuntimeError("down")])
        resp = client.post(
            "/v1/copywriting/car",
            json={"title": "丰田 赛那"},
            headers={"Authorization": f"Bearer {internal_token(scope='copywriting')}"},
        )
    assert resp.status_code == 200
    assert resp.json()["degraded"] is True


def test_文案_超长400_多余字段422_权限403():
    reset_sse_exit_event()
    header = {"Authorization": f"Bearer {internal_token(scope='copywriting')}"}
    with TestClient(app) as client:
        extra = client.post(
            "/v1/copywriting/car",
            json={"title": "车", "merchantId": 2},
            headers=header,
        )
        assert extra.status_code == 422
        forbidden = client.post(
            "/v1/copywriting/car",
            json={"title": "车"},
            headers={"Authorization": f"Bearer {internal_token(scope='chat')}"},
        )
        assert forbidden.status_code == 403


def test_文案_直接构造超长入参返回400():
    import asyncio

    import pytest
    from fastapi import HTTPException

    from app.chat.copywriting import CopywritingCar, copywriting_car

    car = CopywritingCar.model_construct(
        title="车" * 120, tags="标" * 255, description="长" * 600, displacement="x" * 30,
        category=None, seatNum=None, gearbox=None, energy=None, dayPrice=None,
    )
    with pytest.raises(HTTPException) as exc:
        asyncio.run(copywriting_car(car, None))
    assert exc.value.status_code == 400
    assert exc.value.detail == "车辆文案入参文本总长度不能超过 1000 字"
