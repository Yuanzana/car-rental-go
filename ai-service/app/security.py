"""兼容旧导入路径：内部 JWT 校验定义在 app.core.security。"""
from app.core.security import (
    ALLOWED_SCOPES,
    CHAT_SCOPE,
    COPYWRITING_SCOPE,
    KB_ADMIN_SCOPE,
    Claims,
    current_session_id,
    current_token,
    current_user_id,
    require_chat,
    require_copywriting,
    require_internal,
    require_kb_admin,
    require_scope,
)

__all__ = [
    "ALLOWED_SCOPES",
    "CHAT_SCOPE",
    "COPYWRITING_SCOPE",
    "KB_ADMIN_SCOPE",
    "Claims",
    "current_session_id",
    "current_token",
    "current_user_id",
    "require_chat",
    "require_copywriting",
    "require_internal",
    "require_kb_admin",
    "require_scope",
]
