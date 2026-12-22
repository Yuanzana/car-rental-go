# car-rental-go

汽车租赁平台 Go 重写版：将原项目 `D:\汽车租赁`（Java 17 / Spring Boot + Python FastAPI/LangGraph + Vue 3 JavaScript）按桌面设计文档 00–19 完整重写为 **Go 后端 + Vue 3 + TypeScript 前端 + Python AI/RAG 服务**。原项目保持只读不动，本仓库独立构建与部署（Compose 项目名 `car-rental-go`，容器前缀 `car-rental-go-*`）。

| 部分 | 选型 |
|---|---|
| 后端 | Go 1.24+（gin + sqlx + go-sql-driver/mysql + go-redis v9 + golang-jwt v5 + x/crypto/bcrypt + shopspring/decimal），`cmd/api` + `cmd/worker` |
| 前端 | Vue 3 + TypeScript + Vite 5 + Element Plus + ECharts + Pinia + Vue Router；Vitest + happy-dom |
| AI 服务 | Python 3.12 + FastAPI + LangGraph + LangChain（DeepSeek 对话、百炼 DashScope Embedding/Rerank、Milvus 2.6 混合检索 BM25 + dense、PyMuPDF / python-docx 解析） |
| 数据与缓存 | MySQL 8.4（基线 `sql/schema.sql`，51 张表）+ Redis 7（普通版，不再依赖 RediSearch/Chroma） |
| 入口 | Nginx 前端容器监听 8080，宿主机映射 **8090**；反代 `/api/`，拒绝 `/internal/` |

设计文档（模块 01–19 与总纲）位于桌面 `汽车租赁Go重写-设计文档\`；接口契约的唯一来源是本仓库 `backend/api/openapi.yaml`（OpenAPI 3.0.3，**125 个操作** = 112 个 `/api/**` + 13 个 `/internal/**`），各模块契约测试校验「注册路由集合 == OpenAPI 对应 tag 集合」。

## 已实现范围（模块 01–19）

| 模块 | 内容 | 主要路由/能力 |
|---|---|---|
| 01 认证与安全 | 用户 JWT（HS256，7200s）、每请求回查 `status`/`token_version`、`RequireUser`/`RequireRole`、服务端注销（递增 `token_version`）、内部 JWT（`chat`/`kb_admin`=900s/`copywriting`）、CORS、BCrypt 72 字节策略、登录限流、演示账号生命周期 | `/api/auth/{login,register,me,logout}` |
| 02 公共数据 | 健康检查（MySQL + Redis）、公开配置、品牌/网点/保险/地区（内嵌 34 省 346 市）、`BlobStore` 本地文件存储 | `/api/{health,public/*}` |
| 03 车辆 | 车辆搜索（11 个筛选/排序白名单/租期占用）、公开详情、价格日历、行为埋点 | `/api/cars`, `/api/cars/{id}`, `/api/cars/{id}/calendar` |
| 04–06 收藏/预约/推荐 | 收藏切换/列表/状态；预约创建/我的/取消（车辆行锁 + ±1h 冲突）；UserCF 首页推荐、相似车、行为埋点 | `/api/favorites/**`, `/api/appointments/**`, `/api/recommend/**`, `/api/cars/{id}/similar` |
| 07 评价 | 车辆评价分页、订单完成后提交评价并重算车辆评分 | `/api/cars/{id}/reviews`, `/api/orders/{orderNo}/review` |
| 08 订单 | 预览、创建（幂等）、支付、取消、改期、续租、详情/我的订单、超时关单任务 | `/api/orders/**`（9 个接口） |
| 09–10 钱包/会员与优惠券 | 余额、流水、充值、提现（幂等）；会员等级/成长值/积分、优惠券领取与核销 | `/api/wallet/**`, `/api/benefits/**` |
| 11 费用规则 | 规则列表、管理端查询/修改 | `/api/fee-rules`, `/api/admin/fee-rules/**` |
| 12 合同 | 首次访问生成并归档 PDF、版本历史、下载、校验、签署（存证摘要/证书号）、作废；纯 Go PDF + 内嵌中文字体子集 | `/api/orders/{orderNo}/contract*`（5 个租客接口 + 2 个管理端只读） |
| 13 取还车检查 | 照片暂存上传（魔数/配额/限流）、提交还车检查（正常单自动结算，异常单转人工审核）、车商/管理端审核、照片访问、暂存清理任务 | `/api/uploads/inspection-photo`, `/api/orders/{orderNo}/inspections*`, `/api/merchant|admin/inspections/**`, `/api/inspections/photos/{photoId}/file` |
| 14 车商端 | 入驻申请/资料、工作台、车辆管理（发布/编辑/上下架/日历）、订单核销（取车；旧还车口保留为固定业务错误）、预约处理、AI 文案（白名单入参 + 本地模板降级 + 5/分钟 30/天限流） | `/api/merchant/**`（15 个接口） |
| 15 管理端 | 看板 5 项（总览/趋势/分类/城市/AI 工具统计）、车商/车辆审核、订单监管与全额退款、用户管理/重置密码、系统配置、网点管理 | `/api/admin/**`（非 KB 共 19 个接口） |
| 16 AI 网关与内部接口 | SSE 流式转发（meta/delta/tool/retrieval/sources/done/error，超时与断开处理）、会话/消息/删除、Redis 限流、会话锁、会话清理任务；13 个 `/internal/**` 内部接口（内部 JWT scope 校验） | `/api/ai/**`, `/internal/**` |
| 17 AI 服务（Python） | 保留 LangGraph 外层图（agent ⇄ tools、groundedness、compact）、DeepSeek 模型与脚本化测试模型、无 Key 降级、工具调用、文案生成、会话记忆与滚动摘要、SSE 心跳 | `/v1/health`, `/v1/chat/stream`, `/v1/chat`, `/v1/sessions/{id}`, `/v1/copywriting/car` |
| 19 RAG 知识库 | 管理端 A1–A12：文本文档创建/文件上传(PDF/DOCX/MD/TXT ≤8MB)/元数据与正文修改/重建/删除/召回测试/任务队列/重试/评测/检索日志；持久化任务 `ai_kb_index_job` + worker 领取/重试/孤儿恢复 + Redis `kb:sync-lock`；Milvus 父子分块混合检索、重排、相关性判定、改写重查、外网兜底（默认关闭）、来源与 grounding 统计 | `/api/admin/kb/**`（12 个）、`/v1/kb/**`（6 个）、内部回调 C1–C6、SSE 新事件 |
| 18 前端 | 27 个页面组件按角色拆分迁移为 TypeScript（portal / merchant / admin），知识库管理拆分为上传/阶段/任务/召回测试/评测/检索日志组件，聊天支持检索进度/来源/`done.rag` | 宿主机 `http://localhost:8090` |

## 目录结构

```text
car-rental-go/
├── backend/
│   ├── cmd/api/main.go              # HTTP 服务入口；--healthcheck 探活
│   ├── cmd/worker/main.go           # 定时任务：订单超时关单、检查暂存清理、AI 会话清理、知识库索引任务
│   ├── internal/
│   │   ├── auth public car favorite appointment recommend review order wallet benefit feerule
│   │   ├── contract inspection merchant admin aigw internalapi job public
│   │   ├── order/domain/daterange  # 租期自然日与占用结束日纯函数
│   │   ├── platform/{apperr,config,auth,decimalx,timex,httpx,store}
│   │   └── testsupport              # 集成测试 MySQL 测试库与 GET_LOCK 串行化
│   ├── api/openapi.yaml             # 125 个操作接口契约
│   ├── migrations/000001_baseline.up.sql
│   ├── Dockerfile                   # golang:1.24 构建 + debian 非 root 运行
│   └── go.mod / go.sum
├── ai-service/
│   ├── app/core/{config,security,backend,runtime,sse,events,tokens,regions}.py
│   ├── app/llm/                     # DeepSeek 构建 / 脚本化模型
│   ├── app/chat/                    # 对话 graph/service/routes/记忆/groundedness/usage/文案
│   ├── app/tools/                   # 7 个工具（车辆/订单/钱包/推荐/政策检索转发）与日志队列
│   ├── app/rag/                     # ingest 解析与父子分块、retrieve 混合检索/重排/打分/改写/组装、web、evaluate、store(Milvus)
│   ├── app/kb/routes.py             # /v1/kb/** B1–B6
│   ├── evaluation/                  # 检索评测集 retrieval_dataset.json + 48 条对话评测集/离线基线/夹具
│   ├── tests/                       # 对话、工具、入库、解析、分块、检索管线、知识库路由、评测测试
│   ├── requirements.txt / requirements-dev.txt / Dockerfile
├── frontend/
│   ├── src/{api,components,composables,data,layouts,router,stores,styles,types,utils,views}/
│   ├── tests/                       # Vitest 测试
│   ├── nginx.conf / nginx.main.conf / Dockerfile
│   └── package.json / vite.config.ts / vitest.config.ts / tsconfig.json
├── sql/schema.sql                   # 51 张表基线 + 种子数据
├── scripts/                         # bootstrap_env.py、init-test-db.sql
├── docker-compose.yml               # 项目名 car-rental-go（mysql/redis/milvus/backend/worker/ai-service/frontend）
├── docker-compose.dev.yml           # 本地开发覆盖：127.0.0.1 映射 13306/16379/18080 + 测试库
├── .env.example  .gitignore  README.md
```

## 服务与端口

| Compose 服务 | 容器名 | 端口 | 说明 |
|---|---|---|---|
| `frontend` | `car-rental-go-frontend` | 宿主机 **8090** → 容器 8080 | Nginx 托管 SPA；反代 `/api/`（`/api/ai/` 请求体 32k、SSE 关缓冲、读超时 300s）；拒绝 `/internal/` |
| `backend` | `car-rental-go-backend` | 容器 8080（dev 覆盖映射 `127.0.0.1:18080`） | Go API |
| `worker` | `car-rental-go-worker` | 无 | 后台定时任务 |
| `ai-service` | `car-rental-go-ai` | 容器 8000（不对外发布） | Python AI/RAG 服务 |
| `milvus` | `car-rental-go-milvus` | 容器 19530 / 9091（不对外发布） | 单容器 Milvus 2.6 standalone（内嵌 etcd + 本地存储），数据 `./docker-data/milvus` |
| `mysql` | `car-rental-go-mysql` | 容器 3306（dev 映射 `127.0.0.1:13306`） | MySQL 8.4，数据 `./docker-data/mysql` |
| `redis` | `car-rental-go-redis` | 容器 6379（dev 映射 `127.0.0.1:16379`） | 普通 Redis 7，数据 `./docker-data/redis` |

## 环境变量

模板见 `.env.example`，本地首次运行 `python scripts/bootstrap_env.py` 会复制模板并生成随机强密钥（只打印变量名，不打印值）。真实密钥只写入被 `.gitignore` 忽略的 `.env`。

| 变量 | 用途 | 说明 |
|---|---|---|
| `DB_ROOT_PASSWORD` / `DB_USERNAME` / `DB_PASSWORD`、`REDIS_PASSWORD` | MySQL / Redis | 必填；应用使用最小权限账号 `car_app` |
| `APP_JWT_SECRET`、`APP_INTERNAL_SECRET` | 用户/内部 JWT | 各 ≥32 字节且互不相同；**`APP_INTERNAL_SECRET` 同时下发给 AI 服务**作为内部 JWT 校验密钥 |
| `SPRING_PROFILES_ACTIVE` / `APP_ENV` / `DEMO_ACCOUNTS_ENABLED` / `DEMO_ACCOUNT_PASSWORD` | 运行环境与演示账号 | 生产须 `SPRING_PROFILES_ACTIVE=prod`、`APP_ENV=production`、演示账号关闭；本地 `local-demo` 可开启演示账号（`admin`/`merchant`/`user`） |
| `SWAGGER_ENABLED` / `ALLOW_INSECURE_DEV_SECRETS` | 安全开关 | Swagger 默认关闭；非严格环境同样拒绝仓库默认 JWT 密钥，仅本地裸机开发可显式设 `ALLOW_INSECURE_DEV_SECRETS=true` 放行 |
| `CORS_ALLOWED_ORIGINS` | 浏览器跨域来源 | 生产环境（`prod`/`APP_ENV=production`）启动时校验：必须为明确 `https://` 来源，禁止通配符与 `localhost`/`127.0.0.1` |
| `AI_BASE_URL` / `AI_MODEL_NAME` / `AI_INDEX_TIMEOUT_SECONDS` / `AI_REBUILD_TIMEOUT_SECONDS` / `AI_KB_FILE_MAX_BYTES` | Go → AI 与知识库任务 | 默认 `http://ai-service:8000` / `deepseek-chat` / `600` / `900` / `8388608` |
| `AI_TURN_TIMEOUT_SECONDS` / `AI_KB_PDF_MAX_PAGES` / `AI_KB_MAX_EXTRACTED_CHARS` / `AI_KB_DOCX_MAX_EXPANDED_BYTES` | AI 单轮超时与知识库解析上限 | 默认 `45` / `300` / `2000000` / `67108864`（AI 解析在独立线程执行，超限返回解析错误） |
| `AI_HISTORY_MAX_CHARS` / `AI_HISTORY_MAX_MESSAGES` | 对话历史预算 | 默认 `12000` / `30`；限制单轮请求 `history` 的条数与总字符数，防止非交替历史绕过轮次窗口 |
| `AI_WEB_USER_DAILY_LIMIT` / `AI_WEB_GLOBAL_DAILY_LIMIT` | 外网搜索每日配额 | 默认 `10` / `100`；Compose 中 AI 服务复用 Redis 跨进程共享计数（未配置 Redis 时回退进程内计数，Redis 故障时按超限处理） |
| `DEEPSEEK_API_KEY` / `DEEPSEEK_BASE_URL` | 对话模型 | 留空走降级话术（仍可启动） |
| `DASHSCOPE_API_KEY` / `DASHSCOPE_BASE_URL` | Embedding + Rerank（百炼） | 留空时知识库入库/检索返回 503；`AI_EMBEDDING_MODEL=text-embedding-v3`、`AI_EMBEDDING_DIM=1024`、`AI_RERANK_MODEL=qwen3-rerank` |
| `MILVUS_URI` / `MILVUS_TOKEN` / `MILVUS_COLLECTION` / `MILVUS_ALIAS` | 向量库 | 默认 `http://milvus:19530` / 空 / `kb_chunks` / `kb_active` |
| `AI_WEB_SEARCH_ENABLED` / `AI_WEB_SEARCH_PROVIDER` / `AI_WEB_SEARCH_API_KEY` | 外网兜底 | 默认关闭（`false`/`none`）；provider 可选 `zhipu`/`bocha`/`tavily` |
| `AI_RAG_GRADE_ENABLED` / `AI_RAG_RERANK_ENABLED` / `AI_GROUNDEDNESS_ENABLED` | RAG 管线开关 | 默认均开启：相关性判定、云端重排、有据性自检 |
| `FRONTEND_PORT` | 宿主机前端端口 | 默认 `8090` |
| `STORAGE_LOCAL_DIR` | 本地文件存储 | Compose 内 `/app/data/uploads`，挂载命名卷 `uploads`（合同 PDF、检查照片、知识库源文件） |

## 快速开始

```bash
cd /d/car-rental-go
python scripts/bootstrap_env.py          # 生成 .env（随机 DB/Redis 口令与 JWT 密钥）
# 如需真实 AI 能力，在 .env 填入 DEEPSEEK_API_KEY 与 DASHSCOPE_API_KEY

# 本地/开发（发布依赖端口与测试库）
docker compose -f docker-compose.yml -f docker-compose.dev.yml up -d --build

# 生产/完整栈（只对宿主机暴露 8090）
docker compose up -d --build

# 可选：导入演示数据（100 辆车 + 封面 + 全国演示网点；以 profile 方式手动触发）
docker compose --profile seed run --rm seed
```

- 前端入口：<http://localhost:8090>（Nginx 静态站点 + `/api/` 反代）
- 开发直连 API：<http://127.0.0.1:18080>（`docker-compose.dev.yml` 映射）；健康检查 `GET /api/health` 同时探测 MySQL 与 Redis。
- 开发数据库端口：MySQL `127.0.0.1:13306`、Redis `127.0.0.1:16379`；测试库 `car_rental_test` 由 `scripts/init-test-db.sql` 创建。
- 数据库结构由 `backend/migrations/*.up.sql` 版本化管理：Compose 的 `migrate` 一次性服务在 backend/worker 启动前执行未应用的迁移；旧库（已有业务表但无 `schema_migrations` 记录）只登记基线版本、不重建表。裸机部署可执行 `cd backend && go run ./cmd/migrate`。`sql/schema.sql` 是测试与手工初始化的基线快照（与 `000001_baseline.up.sql` 保持一致），集成测试通过 `testsupport.OpenMySQL` 载入。
- 如果复用模块 19 之前的旧开发库，需要手工升级 `ai_kb_doc`/`ai_kb_chunk` 并新建 `ai_kb_index_job`、`ai_retrieval_log`（全新库无需操作）。
- 本地演示账号由 `DEMO_ACCOUNTS_ENABLED=true` 与 `DEMO_ACCOUNT_PASSWORD` 控制；口令只在 `.env` 中，不写入日志或前端资源。

## 测试与验证

### Go 后端

```bash
cd backend
export PATH="/d/go/bin:$PATH"
set -a; . ../.env; set +a
CR_TEST_MYSQL_DSN="${DB_USERNAME}:${DB_PASSWORD}@tcp(127.0.0.1:13306)/car_rental_test?parseTime=true&loc=Asia%2FShanghai&clientFoundRows=true" \
CR_TEST_REDIS_ADDR=127.0.0.1:16379 CR_TEST_REDIS_PASSWORD="$REDIS_PASSWORD" \
go test ./... -count=1
```

- 集成测试使用 `internal/testsupport.OpenMySQL`（首次载入 `sql/schema.sql`，通过 MySQL `GET_LOCK` 串行化各测试包）；`internal/aigw` 的 Redis/MySQL 集成测试需要 `CR_TEST_REDIS_ADDR`/`CR_TEST_REDIS_PASSWORD`。
- 未设置 `CR_TEST_MYSQL_DSN` 时 MySQL 集成测试自动跳过；纯单元/契约测试始终运行。
- 各模块 `contract_test.go` 校验注册路由与 `api/openapi.yaml` 对应 tag 的路由集合一致；`go vet ./...`、`gofmt -l .` 应保持干净。

### Python AI 服务

```bash
cd ai-service
python -m venv .venv && . .venv/Scripts/activate    # Windows Git Bash
pip install -r requirements-dev.txt
pytest -q
```

测试默认使用脚本化模型与内存/伪 Milvus，不需要真实模型密钥；覆盖对话流/记忆/groundedness/文案、工具调用、解析器、父子分块、入库任务、检索管线、Web 兜底、检索评测、对话评测（48 条用例与离线规则基线）与 `/v1/kb/**` 路由。离线对话评测可直接运行 `python -m evaluation.run_eval --mode offline`。

### 前端

```bash
cd frontend
npm ci
npm run typecheck
npm run test
npm run build
```

### 接口契约

- `backend/api/openapi.yaml` 描述 125 个操作；描述文字与错误码以桌面设计文档模块接口文档为准。
- 内部接口（`/internal/**`）只接受内部 JWT（`/internal/kb/*` 要求 `scope=kb_admin`，其余 `chat`），Nginx 拒绝外网访问。

## 运行说明与边界

- **数据库迁移与引用完整性**：结构变更通过 `backend/migrations/`（嵌入 `cmd/migrate`，`schema_migrations` 记录版本，MySQL 命名锁防并发）执行；表间关系由应用层事务维护、不建数据库外键，worker 的 `data-integrity-check` 任务每日巡检核心父子关系孤儿数据并记录告警（只读，不自动删除）。
- **演示数据与回滚**：`sql/seed_cars_100.sql` 可在空库或已有基础种子数据上幂等执行，封面与全国网点分别由 `sql/seed_car_images.sql`、`sql/seed_regions.sql` 补充；`sql/rollback_seed_cars_100.sql` 可回滚测试车辆（已有订单关联的车辆会保留）。
- **网络分段与资源限制**：前端容器只加入 `edge` 网络（仅可访问 backend），MySQL/Redis/Milvus/AI/worker/migrate 只加入 `data` 网络；各服务在 Compose 中配置了 CPU/内存上限。
- **认证与注销**：登录使用用户 JWT（HS256）；退出登录会调用 `POST /api/auth/logout` 递增 `token_version`，使该用户此前签发的令牌在鉴权中间件处立即失效。
- **AI 服务边界**：历史消息按条数与总字符数双重限流；会话标识必须属于当前认证用户（`s_{userId}_` 前缀）；非流式接口同样回填真实 token/耗时；检索评分、查询改写、忠实度检查与文案提示词统一清洗不可信文本；AI 服务启动时校验内部 JWT 密钥并复用 Redis 共享外网搜索配额。
- **文件存储**：`BlobStore` 本地实现带三道路径穿越检查、同目录临时文件 + rename 原子落盘；合同 PDF、检查照片、知识库源文件均通过数据库保存相对 objectKey。
- **知识库**：入库为持久化任务队列（`ai_kb_index_job`），worker 每 3 秒领取，Redis `kb:sync-lock` 串行化入库/删除/重建；`revision` 乐观校验丢弃过期任务；失败按 30s×尝试次数退避，最多 3 次。文档修改仅元数据时不重建索引；替换正文/重建单篇重置为 `UPLOADED` 并入队。
- **Milvus**：单容器 standalone 通过 `ETCD_USE_EMBED=true` + `COMMON_STORAGETYPE=local` 内嵌 etcd 与本地存储，数据落在项目自己的 `./docker-data/milvus`，不触碰宿主机上其它 Milvus。
- **旧栈隔离**：原项目 `D:\汽车租赁` 保持只读；不执行旧栈 compose/git 操作；不做全局 Docker prune。新栈容器名统一 `car-rental-go-*`。
- **已知取舍**：`PUT /api/merchant/orders/{orderNo}/return` 保留为死接口并固定返回业务错误（与接口文档一致）；旧数据（含 Chroma 向量）不迁移；外网搜索默认关闭；`wallet_flow.type=6` 语义保持现状。
