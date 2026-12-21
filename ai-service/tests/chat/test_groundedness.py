import asyncio

from langchain_core.messages import AIMessage

from app.chat.groundedness import check_groundedness
from app.llm.scripted import ScriptedChatModel
from support import usage


def test_忠实度自检通过():
    model = ScriptedChatModel(script=[AIMessage('{"grounded": true, "unsupported": []}', usage_metadata=usage(10, 5))])
    assert asyncio.run(check_groundedness(model, "押金 3 个工作日退回[1]。", "资料：3 个工作日内原路退回")) is True


def test_忠实度自检不通过():
    model = ScriptedChatModel(
        script=[AIMessage('```json\n{"grounded": false, "unsupported": ["5 个工作日"]}\n```')]
    )
    assert asyncio.run(check_groundedness(model, "5 个工作日退回", "资料：3 个工作日内原路退回")) is False


def test_非法输出重试一次后成功():
    model = ScriptedChatModel(
        script=[AIMessage("不是 JSON"), AIMessage('{"grounded": true, "unsupported": []}')]
    )
    assert asyncio.run(check_groundedness(model, "回答", "资料")) is True
    assert len(model.calls) == 2


def test_模型调用失败返回None():
    model = ScriptedChatModel(script=[RuntimeError("boom"), RuntimeError("boom")])
    assert asyncio.run(check_groundedness(model, "回答", "资料")) is None


def test_空回答或空资料不调用模型():
    model = ScriptedChatModel(script=[AIMessage('{"grounded": true}')])
    assert asyncio.run(check_groundedness(model, "", "资料")) is None
    assert asyncio.run(check_groundedness(model, "回答", "")) is None
    assert model.calls == []
