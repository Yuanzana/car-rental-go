"""粗略 token 估算：中文约 0.6 token/字，其它字符约 0.3 token/字。"""


def estimate_tokens(*texts: str) -> int:
    cjk = other = 0
    for text in texts:
        for ch in text or "":
            if ch.isspace():
                continue
            if "\u4e00" <= ch <= "\u9fff" or "\u3000" <= ch <= "\u303f" or "\uff00" <= ch <= "\uffef":
                cjk += 1
            else:
                other += 1
    return round(cjk * 0.6 + other * 0.3)
