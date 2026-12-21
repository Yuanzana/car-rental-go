"""兼容旧导入路径：配置定义在 app.core.config。"""
from app.core.config import Settings, get_settings, settings

__all__ = ["Settings", "get_settings", "settings"]
