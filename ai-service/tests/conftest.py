"""pytest 全局设置：在任何 app 模块导入之前生效。"""
import os

# 测试不访问真实模型 / 后端 / Milvus / 外网
os.environ["APP_ENV"] = "dev"
os.environ["DEEPSEEK_API_KEY"] = ""
os.environ["DASHSCOPE_API_KEY"] = ""
os.environ["AI_WEB_SEARCH_ENABLED"] = "false"
os.environ["AI_WEB_SEARCH_PROVIDER"] = "none"
os.environ["AI_WEB_SEARCH_API_KEY"] = ""
os.environ["BACKEND_BASE_URL"] = "http://127.0.0.1:1"
os.environ["MILVUS_URI"] = "http://127.0.0.1:1"
os.environ["INTERNAL_JWT_SECRET"] = "test-internal-secret-please-change-32b"
os.environ["AI_MODEL"] = "deepseek-chat"

