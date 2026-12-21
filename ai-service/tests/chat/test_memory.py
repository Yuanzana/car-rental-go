import asyncio

from langchain_core.messages import AIMessage, HumanMessage, SystemMessage, ToolMessage
from langgraph.checkpoint.memory import InMemorySaver

from app.chat.graph import build_graph
from app.chat.memory import dialogue, window_messages
from app.chat.prompts import SUMMARY_PROMPT
from app.core.config import settings
from app.llm.scripted import ScriptedChatModel
from support import tool_call


def turn(i: int) -> list:
    return [HumanMessage(content=f"问题{i}"), AIMessage(content=f"回答{i}", id=f"a{i}")]


def history(n: int) -> list:
    return [m for i in range(1, n + 1) for m in turn(i)]


def humans(messages) -> list:
    return [m.content for m in messages if isinstance(m, HumanMessage)]


def test_窗口只保留最近六轮_并丢掉历史里的旧system消息():
    messages = [SystemMessage(content="旧版落进历史的 system 提示", id="system-prompt"), *history(9)]
    window = window_messages(messages)
    assert humans(window) == [f"问题{i}" for i in range(4, 10)]
    assert not any(isinstance(m, SystemMessage) for m in window)


def test_不足六轮时全部保留():
    assert humans(window_messages(history(3))) == ["问题1", "问题2", "问题3"]


def test_往轮的大段工具结果只留占位_当前轮的原样保留():
    old_result = ToolMessage(content="x" * 500, tool_call_id="call_1", name="get_wallet")
    new_result = ToolMessage(content="y" * 500, tool_call_id="call_2", name="get_wallet")
    messages = (
        turn(1)
        + [
            HumanMessage(content="问题2"),
            AIMessage("", tool_calls=[tool_call("get_wallet", {}, "call_1")], id="a2"),
            old_result,
            AIMessage(content="回答2", id="a2b"),
            HumanMessage(content="问题3"),
            AIMessage("", tool_calls=[tool_call("get_wallet", {}, "call_2")], id="a3"),
            new_result,
        ]
    )
    results = [m for m in window_messages(messages) if isinstance(m, ToolMessage)]
    assert results[0].content == "（较早的工具结果已省略）"
    assert results[0].tool_call_id == "call_1" and results[0].name == "get_wallet"
    assert results[1].content == "y" * 500


def test_摘要截断按完整轮次回退():
    messages = []
    for i in range(1, 4):
        messages += [
            HumanMessage(content=f"问题{i}"),
            AIMessage(content=f"回答{i}" + "细节" * 150),
        ]
    text, used = dialogue(messages)
    assert "问题1" in text and "回答1" in text
    assert used % 2 == 0  # 只落在完整轮次末尾


def test_掉出窗口的对话合并进滚动摘要():
    script = [
        AIMessage(f"回答{i}", id=f"a{i}") for i in range(1, 8)
    ] + [AIMessage("摘要1：用户想要七座车", id="sum1"), AIMessage("回答8", id="a8")]
    model = ScriptedChatModel(script=script)
    graph = build_graph(model, checkpointer=InMemorySaver(), use_checkpointer=True)
    config = {"configurable": {"thread_id": "t"}}

    def ask(i):
        return asyncio.run(
            graph.ainvoke({"messages": [HumanMessage(content=f"问题{i}")]}, config=config)
        )

    for i in range(1, 7):
        ask(i)
    assert len(model.calls) == 6
    result = ask(7)
    state = asyncio.run(graph.aget_state(config))
    assert result["messages"][-1].content == "回答7"
    assert state.values["summary"] == "摘要1：用户想要七座车"
    summary_request = model.calls[7]
    assert summary_request[0].content == SUMMARY_PROMPT
    assert "问题1" in summary_request[1].content and "回答1" in summary_request[1].content
    assert "问题2" not in summary_request[1].content
    assert settings.history_turns == 6


def test_摘要失败不影响回答_也不推进游标():
    script = [
        AIMessage(f"回答{i}", id=f"a{i}") for i in range(1, 8)
    ] + [RuntimeError("summary down"), AIMessage("回答8", id="a8"), AIMessage("摘要ok", id="sum")]
    model = ScriptedChatModel(script=script)
    graph = build_graph(model, checkpointer=InMemorySaver(), use_checkpointer=True)
    config = {"configurable": {"thread_id": "t"}}

    def ask(i):
        return asyncio.run(
            graph.ainvoke({"messages": [HumanMessage(content=f"问题{i}")]}, config=config)
        )

    for i in range(1, 8):
        result = ask(i)
    assert result["messages"][-1].content == "回答7"
    state = asyncio.run(graph.aget_state(config))
    assert not state.values.get("summary")

    ask(8)
    retry = model.calls[9][1].content
    assert "问题1" in retry and "问题2" in retry
    state = asyncio.run(graph.aget_state(config))
    assert state.values["summary"] == "摘要ok"
