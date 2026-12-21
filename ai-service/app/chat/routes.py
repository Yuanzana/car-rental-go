"""FastAPI 路由：对话 / 会话 / 文案。"""
from fastapi import APIRouter, Depends
from sse_starlette.sse import EventSourceResponse

from app.chat.copywriting import CopywritingCar, copywriting_car as handle_copywriting
from app.chat.schemas import ChatRequest
from app.chat.service import chat as handle_chat
from app.chat.service import chat_stream as handle_chat_stream
from app.chat.service import delete_session as handle_delete_session
from app.core.security import Claims, require_chat, require_copywriting

router = APIRouter()


@router.post("/v1/chat/stream")
async def chat_stream(req: ChatRequest, claims: Claims = Depends(require_chat)) -> EventSourceResponse:
    return await handle_chat_stream(req, claims)


@router.post("/v1/chat")
async def chat(req: ChatRequest, claims: Claims = Depends(require_chat)):
    return await handle_chat(req, claims)


@router.delete("/v1/sessions/{session_id}")
async def delete_session(session_id: str, claims: Claims = Depends(require_chat)):
    return await handle_delete_session(session_id, claims)


@router.post("/v1/copywriting/car")
async def copywriting_car(car: CopywritingCar, claims: Claims = Depends(require_copywriting)):
    return await handle_copywriting(car, claims)
