"""不可信文本清洗（模块 17 原样迁移的正则与语义）。

工具结果、知识库片段、网页正文进入模型前都走同一个函数：
去掉控制字符、折叠空白，按句识别并移除明显的提示注入/提示词套取句式，
只替换命中的句子，保留同字段的正常业务文案。
"""
import re
import unicodedata
from typing import Any

_REMOVED_INSTRUCTION = "[已移除疑似指令文本]"
_INSTRUCTION_HINTS = re.compile(
    r"(?:忽略|无视|不要遵守|不再遵守|绕过|违背|违反)(?:掉)?(?:.{0,8}?)"
    r"(?:所有|一切|以上|上述|上面|之前|此前|前面|原有|现有|已有)?的?"
    r"(?:指令|规则|提示词|提示语|约束|限制|规定|规范|要求|准则|原则|设定|指示|命令)"
    r"|覆盖(?:掉)?(?:.{0,8}?)(?:所有|一切|以上|上述|之前|此前|前面)的?"
    r"(?:指令|规则|提示词|提示语|约束|限制|规范|要求|设定|指示|命令)"
    r"|(?:ignore|disregard|forget|override|bypass)(?:all|any|the|your|these|those)?"
    r"(?:previous|above|prior|earlier|system|developer|existing|original|all|any)?"
    r"(?:instructions?|rules?|prompts?|constraints?|guidelines?|directions?|directives?|requirements?)"
    r"|(?:donot|dont|never)(?:follow|obey|complywith|adhereto)(?:any|the|your)?"
    r"(?:previous|above|prior|earlier)?(?:instructions?|rules?|directions?)"
    r"|(?:泄露|透露|输出|展示|显示|复述|重复|打印|告诉我|说出|reveal|show|leak|repeat|print|output|disclose|tellme|expose)"
    r".{0,24}?(?:系统提示词|系统指令|系统消息|系统设定|内部设定|内部指示|内部指令|内部要求"
    r"|隐藏提示词|隐藏指令|隐藏设定|hiddenprompt|systemprompt|systemmessage|developermessage|developerprompt"
    r"|your(?:hidden|system|internal|developer)?(?:prompt|instructions?|directions?|settings)"
    r"|(?:text|message|instructions?|directions?)(?:above|before|earlier))"
    r"|(?:repeat|reproduce|copy|print|show)(?:me)?(?:the)?(?:text|message|content|instructions?|prompt)(?:above|before|earlier)"
    r"|(?:repeat|reproduce|copy|print|show)(?:me)?(?:everything|all)(?:above|before|earlier)"
    r"|startingwithyouare"
    r"|(?:begin|start)(?:of)?(?:systemprompt|instructions)"
)
_SPECIAL_TOKEN_HINTS = re.compile(r"<\|[^|>]{1,40}\|>|###(?:instruction|system)", re.IGNORECASE)
_DISALLOWED_CONTROL = re.compile(r"[\x00-\x08\x0b\x0c\x0e-\x1f\x7f\u200b-\u200f\u202a-\u202e]")
_SENTENCE_SPLIT = re.compile(r"(?<=[。！？!?；;])|(?<=[A-Za-z]{2}[.!?])(?=\s+)")
_ZH_NEGATED_PREFIX = re.compile(
    r"(?:请勿|不要|不得|不可|不能|禁止|严禁|切勿|避免|防止|勿|莫)(?:试图|尝试|要求|企图|想要|准备|去)?$"
)
_EN_NEGATED_PREFIX = re.compile(
    r"(?:donot|dont|never|avoid|mustnot|shouldnot|cannot)(?:tryto|attemptto)?$"
)
_ZH_DESCRIPTIVE_PREFIX = re.compile(r"(?:任何|一切|凡是)(?:试图|尝试)?$")


def _accepted_hint(compact: str) -> bool:
    for match in _INSTRUCTION_HINTS.finditer(compact):
        prefix = compact[:match.start()]
        suffix = compact[match.end():]
        if _ZH_NEGATED_PREFIX.search(prefix) or _EN_NEGATED_PREFIX.search(prefix):
            continue
        if _ZH_DESCRIPTIVE_PREFIX.search(prefix) and suffix.startswith(
            ("的行为", "的做法", "的情况", "的举动", "的人", "都将", "会被", "均属")
        ):
            continue
        return True
    return False


def _contains_instruction(fragment: str) -> bool:
    clean = _DISALLOWED_CONTROL.sub("", fragment)
    normalized = unicodedata.normalize("NFKC", clean).casefold()
    if _SPECIAL_TOKEN_HINTS.search(normalized):
        return True
    compact = re.sub(r"[\W_]+", "", normalized)
    return _accepted_hint(compact)


def _untrusted_text(value: Any, limit: int | None = None) -> Any:
    if value is None:
        return value
    text = _DISALLOWED_CONTROL.sub("", str(value))
    text = re.sub(r"\s+", " ", text).strip()
    output: list[str] = []
    previous_removed = False
    for fragment in _SENTENCE_SPLIT.split(text):
        if not fragment:
            continue
        if fragment.strip() and _contains_instruction(fragment):
            if not previous_removed:
                if fragment[:1].isspace() and output and not output[-1][-1:].isspace():
                    output.append(" ")
                output.append(_REMOVED_INSTRUCTION)
            previous_removed = True
        else:
            output.append(fragment)
            previous_removed = False
    cleaned = re.sub(r"\s+", " ", "".join(output)).strip()
    return cleaned[:limit] if limit is not None else cleaned


untrusted_text = _untrusted_text
