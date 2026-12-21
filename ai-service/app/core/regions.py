"""全国省市索引：把模型/前端传入的城市名或行政区划编码统一为 cityCode。"""
import json
import re
from functools import lru_cache
from pathlib import Path

_REGIONS_FILE = Path(__file__).with_name("regions.json")


@lru_cache(maxsize=1)
def _index() -> tuple[dict[str, str], dict[str, str]]:
    provinces = json.loads(_REGIONS_FILE.read_text(encoding="utf-8"))
    names: dict[str, str] = {}
    short_names: dict[str, str] = {}
    for province in provinces:
        for city in province["cities"]:
            code = str(city["code"])
            names[city["name"]] = code
            names[city["shortName"]] = code
            short_names[city["shortName"]] = code
    return names, short_names


def city_names() -> dict[str, str]:
    """返回 {城市编码: 常用城市名}，供 system 提示展示当前选择的城市。"""
    return {code: name for name, code in _index()[1].items()}


def resolve_city_code(value: str) -> str:
    """接受 4-12 位数字城市编码或城市中文名；无法识别时原样截断，交由后端按无匹配处理。"""
    text = str(value or "").strip()
    if re.fullmatch(r"\d{4,12}", text):
        return text
    if not text:
        return ""
    names, short_names = _index()
    if text in names:
        return names[text]
    if text.endswith("市"):
        without_suffix = text[:-1]
        if without_suffix in short_names:
            return short_names[without_suffix]
    # 容忍“北京市朝阳区”这类带区县的输入，取最长城市名匹配，避免误用用户界面上一个城市。
    contained = [(name, code) for name, code in names.items() if name and name in text]
    if contained:
        return max(contained, key=lambda item: len(item[0]))[1]
    return text[:20]
