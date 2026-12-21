"""对话请求模型（字段名 snake_case，契约不变）。"""
from pydantic import BaseModel, Field


class HistoryMessage(BaseModel):
    id: int | None = None
    role: str = Field(pattern="^(user|assistant)$")
    content: str = Field(max_length=8000)


class ChatRequest(BaseModel):
    session_id: str = Field(default="", max_length=64)
    request_id: str = Field(default="", max_length=64)
    message: str = Field(min_length=1, max_length=2000)
    city_code: str | None = Field(default=None, max_length=20)
    context: dict = Field(default_factory=dict)
    history: list[HistoryMessage] = Field(default_factory=list, max_length=100)
    summary: str = Field(default="", max_length=800)
    summary_message_id: int = Field(default=0, ge=0)

    model_config = {"populate_by_name": True}
