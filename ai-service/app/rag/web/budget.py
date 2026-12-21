"""外网搜索进程内限额（每用户每天 / 全局每天）。"""
import threading
from datetime import datetime
from zoneinfo import ZoneInfo

from app.core.config import settings


class DailyBudget:
    def __init__(self):
        self._lock = threading.Lock()
        self._date = ""
        self._global = 0
        self._users: dict[int, int] = {}

    @staticmethod
    def _today() -> str:
        try:
            tz = ZoneInfo(settings.timezone)
        except Exception:
            tz = ZoneInfo("Asia/Shanghai")
        return datetime.now(tz).strftime("%Y-%m-%d")

    def _roll(self, today: str) -> None:
        if self._date != today:
            self._date = today
            self._global = 0
            self._users = {}

    def try_consume(self, user_id: int | None) -> bool:
        user = int(user_id or 0)
        today = self._today()
        user_limit = max(0, int(settings.web_user_daily_limit))
        global_limit = max(0, int(settings.web_global_daily_limit))
        with self._lock:
            self._roll(today)
            if self._global >= global_limit:
                return False
            if user and self._users.get(user, 0) >= user_limit:
                return False
            self._global += 1
            if user:
                self._users[user] = self._users.get(user, 0) + 1
            return True

    def reset(self) -> None:
        with self._lock:
            self._date = ""
            self._global = 0
            self._users = {}


budget = DailyBudget()
