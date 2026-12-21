"""兼容旧导入路径：省市索引定义在 app.core.regions。"""
from app.core.regions import city_names, resolve_city_code

__all__ = ["city_names", "resolve_city_code"]
