export interface paths {
    "/api/auth/login": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * 登录
         * @description 校验用户名/口令，签发用户 JWT；用户名或口令错误等业务拒绝返回 HTTP 200 + code=5001。
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["LoginReq"];
                };
            };
            responses: {
                /** @description 成功（code=0）或业务失败（code=5001） */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["TokenResponse"] | components["schemas"]["ErrorBody"];
                    };
                };
                400: components["responses"]["BadRequest"];
                429: components["responses"]["TooManyRequests"];
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/auth/register": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * 注册并自动登录
         * @description 注册租客账号、初始化钱包并返回用户 JWT；并发重名由唯一键 uk_username 兜底。
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["RegisterReq"];
                };
            };
            responses: {
                /** @description 成功（code=0）或业务失败（code=5001） */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["TokenResponse"] | components["schemas"]["ErrorBody"];
                    };
                };
                400: components["responses"]["BadRequest"];
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/auth/me": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 当前登录用户资料 */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 当前用户资料；未登录/令牌失效为 401（带 data:null） */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["MeResponse"];
                    };
                };
                401: components["responses"]["Unauthorized"];
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/auth/logout": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * 退出登录
         * @description 递增 token_version 使当前用户此前签发的 JWT 立即失效；需登录。
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 已退出（code=0，data=null） */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            msg: string;
                            data?: unknown;
                        };
                    };
                };
                401: components["responses"]["Unauthorized"];
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/health": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * 依赖健康检查
         * @description 探测 MySQL（SELECT 1）与 Redis（PING）；两项都 UP 返回 200 code=0，否则 503 code=503 且 data 仍完整返回。
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 依赖可用 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["HealthResponse"];
                    };
                };
                /** @description 依赖不可用（code=503，msg=依赖不可用） */
                503: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["HealthResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/public/config": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 公开系统配置 */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 键值对象（只含 encrypted=0 的配置项，值为字符串，NULL 输出空串） */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["ConfigResponse"];
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/public/brands": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 车辆品牌列表 */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 按 sort ASC, id ASC 排序 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            code: number;
                            msg: string;
                            data: components["schemas"]["Brand"][];
                        };
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/public/stores": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 营业中的网点 */
        get: {
            parameters: {
                query?: {
                    /** @description 城市编码；缺失或空串时不按城市过滤 */
                    cityCode?: string;
                };
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 仅 status=1 的网点，按 id ASC 排序；无数据时 data 为 [] */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            code: number;
                            msg: string;
                            data: components["schemas"]["Store"][];
                        };
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/public/insurance": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 上架的保险套餐 */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 仅 status=1 的套餐，按 sort ASC, id ASC 排序 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            code: number;
                            msg: string;
                            data: components["schemas"]["InsurancePackage"][];
                        };
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/public/regions": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 省市两级地区数据 */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 34 个省级条目（含 346 个市级条目），启动时从内嵌 regions.json 读入内存 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            code: number;
                            msg: string;
                            data: components["schemas"]["Region"][];
                        };
                    };
                };
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/cars": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * 车辆搜索（分页）
         * @description 只返回 deleted=0 AND status=1 AND audit_status=1 的车辆；带租期时排除区间 [startDate, endDate) 内存在非可租日历记录的车辆（同日取还结束日按 startDate+1）。空串查询参数按未传处理。
         */
        get: {
            parameters: {
                query?: {
                    cityCode?: string;
                    category?: number;
                    brandId?: number;
                    gearbox?: number;
                    energy?: number;
                    /** @description 日租金下限（c.day_price >= minPrice） */
                    minPrice?: number;
                    /** @description 日租金上限（c.day_price <= maxPrice） */
                    maxPrice?: number;
                    /** @description 最少座位数（c.seat_num >= seats） */
                    seats?: number;
                    /** @description 标题模糊匹配；% 与 _ 不转义 */
                    keyword?: string;
                    /** @description 白名单 price,asc / price,desc / score,desc；其他值静默回落默认 rent_count DESC, id DESC */
                    sort?: string;
                    startDate?: string;
                    endDate?: string;
                    /** @description 小于 1 按 1 处理 */
                    page?: number;
                    /** @description 小于 1 或大于 50 重置为 10 */
                    size?: number;
                };
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 分页结果；records 空时为 [] */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["CarSearchResponse"];
                    };
                };
                400: components["responses"]["BadRequest"];
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/cars/{id}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * 车辆公开详情
         * @description 公开可见口径与搜索一致；可选携带用户 JWT，有效登录时追加一条 user_behavior(view, 1.00) 埋点，令牌无效按游客处理且仍返回 200。响应不含车牌。
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    id: number;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 车辆详情（code=0）或业务拒绝“车辆不存在”（code=5001） */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["CarDetailResponse"] | components["schemas"]["ErrorBody"];
                    };
                };
                400: components["responses"]["BadRequest"];
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/cars/{id}/calendar": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * 车辆价格日历
         * @description 先确认车辆公开可见再校验日期区间；区间两端包含，to 默认为 from+29 天，to-from 最多 90 天（最多 91 天）。没有日历记录的日期输出 status=0、price=车辆日租金；记录 price 为 NULL 时同样回落日租金。
         */
        get: {
            parameters: {
                query?: {
                    /** @description 开始日，默认进程时区的今天 */
                    from?: string;
                    /** @description 结束日（包含），默认 from+29 天 */
                    to?: string;
                };
                header?: never;
                path: {
                    id: number;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 每日日历数组（code=0）或业务拒绝（code=5001：车辆不存在 / 结束日期不能早于开始日期 / 查询区间不能超过 90 天） */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["CalendarResponse"] | components["schemas"]["ErrorBody"];
                    };
                };
                400: components["responses"]["BadRequest"];
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/cars/{id}/similar": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * 相似车辆（路径参数形式，与 /api/recommend/similar 等价）
         * @description 公开。路径 id 必填；其余行为与 /api/recommend/similar 完全一致。
         */
        get: {
            parameters: {
                query?: {
                    /** @description 夹到 1–8 */
                    limit?: number;
                };
                header?: never;
                path: {
                    id: number;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 车辆卡片数组（code=0） */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["RecommendListResponse"];
                    };
                };
                400: components["responses"]["BadRequest"];
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/cars/{id}/reviews": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * 某辆车的评价列表（分页，公开）
         * @description 车辆不存在或不可公开访问（删除/下架/未审核）时返回空页；只返回 status=1 的评价，按评价 id 倒序。page 小于 1 按 1，size 夹到 1–50。用户无昵称时 nickname 为“用户{id}”；content/images/reply 为 NULL 时省略键。
         */
        get: {
            parameters: {
                query?: {
                    page?: number;
                    size?: number;
                };
                header?: never;
                path: {
                    id: number;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 分页评价（code=0） */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["ReviewListResponse"];
                    };
                };
                400: components["responses"]["BadRequest"];
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/orders/{orderNo}/review": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * 对已完成订单提交评价（登录，一单一评）
         * @description 事务内先锁订单行再锁车辆行；订单不存在或不属于当前用户报“订单不存在”，订单状态不是 50 报“订单完成后才能评价”，
         *     车辆不存在报“车辆不存在”，已有评价或唯一键冲突报“该订单已评价”。
         *     插入 status=1 的评价后由数据库聚合重算 car.score（ROUND(AVG(score),1)，无评价回落 5.0），提交不写行为埋点、不改订单状态。
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    orderNo: string;
                };
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["ReviewSubmitReq"];
                };
            };
            responses: {
                /** @description 提交成功（code=0）或业务拒绝（code=5001） */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["ReviewSubmitResponse"] | components["schemas"]["ErrorBody"];
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/favorites/{carId}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * 收藏 / 取消收藏（切换语义）
         * @description 已收藏则取消并返回 favorited=false；未收藏则 INSERT IGNORE 收藏并返回 favorited=true，同时写一条 user_behavior(behavior="favorite", weight=3)。整体在事务内；唯一键 (user_id, car_id) 防止重复行。车辆不存在或已逻辑删除返回 code=5001 车辆不存在（HTTP 200）。
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    carId: number;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 切换结果（code=0）或业务拒绝“车辆不存在”（code=5001） */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["FavoriteToggleResponse"] | components["schemas"]["ErrorBody"];
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/favorites": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * 我的收藏列表
         * @description 按 favorite.id DESC 排序，排除已逻辑删除的车辆；无收藏时 data 为 []。
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 收藏列表 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["FavoriteListResponse"];
                    };
                };
                401: components["responses"]["Unauthorized"];
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/favorites/{carId}/status": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * 车辆收藏状态
         * @description 只查收藏关系，不校验车辆是否存在（不存在的车辆返回 favorited=false）。
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    carId: number;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 是否已收藏 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["FavoriteToggleResponse"];
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/appointments": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * 创建预约（到店看车 / 上门试驾）
         * @description 整体在一个事务里按固定顺序校验：预约时间晚于当前时间 → SELECT ... FOR UPDATE 锁车辆行 → 车辆存在且未删除 → 上架且审核通过 → 同车前后 1 小时内无待确认/已确认预约 → 类型 1/2（缺省 1）→ 网点属于该车商且营业中（缺省取车辆所属网点）→ 插入(status=0) → 写 user_behavior(behavior="appointment", weight=2)。防并发重复预约完全依赖车辆行锁。
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["AppointmentCreateReq"];
                };
            };
            responses: {
                /** @description 创建成功（code=0）或业务拒绝（code=5001） */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["AppointmentCreateResponse"] | components["schemas"]["ErrorBody"];
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/appointments/my": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * 我的预约
         * @description 返回当前用户的全部预约，按 appointment.id DESC 排序；不分页。storeId/storeName/coverImg/remark 可为 null。
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 预约列表 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["AppointmentListResponse"];
                    };
                };
                401: components["responses"]["Unauthorized"];
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/appointments/{id}/cancel": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        /**
         * 取消预约
         * @description 条件更新 SET status=3 WHERE id=? AND user_id=? AND status IN (0,1)；影响 0 行（不存在、非本人、已处理）统一返回 code=5001 预约不存在或已处理。
         */
        put: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    id: number;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 取消成功（code=0，无 data）或业务拒绝（code=5001） */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["SimpleOKResponse"] | components["schemas"]["ErrorBody"];
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
            };
        };
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/recommend/home": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * 首页推荐（基于用户的协同过滤，数据不足退回热门）
         * @description 登录用户。limit 缺省 6，夹到 1–12；cityCode 只作用于热门兜底查询（与原实现一致，协同过滤分支不按城市过滤）。
         *     协同过滤：相似度 = Σ 我在共同行为车辆上的权重（单车累计权重上限 50，相似度累加后也封顶 50）；
         *     分数 = Σ 相似度 × 相似用户对该车权重，只给“我没有行为过的车”打分；输出分四舍五入到 4 位小数并封顶 9999，并列按 carId 升序。
         *     算不出（无行为 / 无相似用户 / 无候选 / 查询失败）回退热门：先排除我有过行为的车，排除后为空则不排除。
         *     协同过滤分支把 score 覆盖为推荐分（Java Double 形态，如 37.25、3.0），reason=和你口味相近的用户也在看；
         *     热门分支 score 为车辆评分（一位小数），reason=近期热门车型。
         *     协同过滤成功时在独立事务内重写 recommend_result 缓存（先删后插），失败只记日志不影响响应。
         */
        get: {
            parameters: {
                query?: {
                    cityCode?: string;
                    /** @description 夹到 1–12 */
                    limit?: number;
                };
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 车辆卡片数组（code=0） */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["RecommendListResponse"];
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/recommend/similar": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * 相似车辆
         * @description 公开。carId 必填（Long）；limit 缺省 4，夹到 1–8。
         *     优先返回同类别、日租金最接近的车（价格差升序、rent_count DESC）；同类别无候选时退回全库价格最近
         *     （价格差升序、rent_count DESC、id DESC）；始终排除参照车辆自己，且只含上架且审核通过的车；参照车辆不存在返回 []。
         *     卡片不含 reason，score 为车辆评分。
         */
        get: {
            parameters: {
                query: {
                    carId: number;
                    /** @description 夹到 1–8 */
                    limit?: number;
                };
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 车辆卡片数组（code=0） */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["RecommendListResponse"];
                    };
                };
                400: components["responses"]["BadRequest"];
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/orders/preview": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * 订单试算
         * @description 公开接口（可选用户 JWT，有效登录才叠加会员折扣与优惠券）。只算钱，不写库、不占档期、不校验档期可订性。
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["OrderCreateReq"];
                };
            };
            responses: {
                /** @description 试算结果（code=0）或业务拒绝（code=5001：车辆不可租 / 保险套餐不存在 / 优惠券相关 / 异地还车费规则未配置） */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["OrderPreviewResponse"] | components["schemas"]["ErrorBody"];
                    };
                };
                400: components["responses"]["BadRequest"];
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/orders": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * 下单
         * @description 登录 + 必填请求头 Idempotency-Key。单事务完成锁用户、幂等检查、未支付订单上限、计价、占位、锁券、时间线与幂等记录。
         */
        post: {
            parameters: {
                query?: never;
                header: {
                    "Idempotency-Key": string;
                };
                path?: never;
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["OrderCreateReq"];
                };
            };
            responses: {
                /** @description 订单详情（code=0）或业务拒绝（code=5001） */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["OrderDetailResponse"] | components["schemas"]["ErrorBody"];
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
                /** @description 同一用户同一 Idempotency-Key 但请求参数不同（code=409） */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["ErrorBody"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/orders/my": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * 我的订单（最近 N 条，非分页）
         * @description 按下单先后倒序；status 为空看全部；limit 缺省 20，小于 1 按 1、大于 50 按 50。
         */
        get: {
            parameters: {
                query?: {
                    /** @description 订单状态码；空串等同未传 */
                    status?: number;
                    /** @description 返回条数，夹到 1–50 */
                    limit?: number;
                };
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 订单实体数组（不含 statusLabel/timeline）；无数据时为 [] */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["OrderListResponse"];
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/orders/{orderNo}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * 订单详情
         * @description 仅订单本人可见；不存在或不属于当前用户统一返回 code=5001 订单不存在。
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    orderNo: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 订单详情（code=0）或业务拒绝（code=5001 订单不存在） */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["OrderDetailResponse"] | components["schemas"]["ErrorBody"];
                    };
                };
                401: components["responses"]["Unauthorized"];
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/orders/{orderNo}/pay": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * 支付订单（钱包余额）
         * @description 登录 + 本人订单 + Idempotency-Key。请求体可省略（缺省 payType=1；{} 或 payType=null 视为 0）。仅状态 10 可支付，扣租金并冻结押金，档期 2→1。
         */
        post: {
            parameters: {
                query?: never;
                header: {
                    "Idempotency-Key": string;
                };
                path: {
                    orderNo: string;
                };
                cookie?: never;
            };
            requestBody?: {
                content: {
                    "application/json": components["schemas"]["OrderPayReq"];
                };
            };
            responses: {
                /** @description 订单详情（code=0）或业务拒绝（code=5001） */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["OrderDetailResponse"] | components["schemas"]["ErrorBody"];
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
                /** @description 同一订单同一 Idempotency-Key 但 payType 不同（code=409） */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["ErrorBody"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/orders/{orderNo}/cancel": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        /**
         * 取消订单
         * @description 登录 + 本人订单 + Idempotency-Key。待支付(10)直接关闭 → 60；待取车(20)按阶梯收手续费后退租金、解冻押金 → 80。请求体可省略。
         */
        put: {
            parameters: {
                query?: never;
                header: {
                    "Idempotency-Key": string;
                };
                path: {
                    orderNo: string;
                };
                cookie?: never;
            };
            requestBody?: {
                content: {
                    "application/json": components["schemas"]["OrderCancelReq"];
                };
            };
            responses: {
                /** @description 订单详情（code=0）或业务拒绝（code=5001） */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["OrderDetailResponse"] | components["schemas"]["ErrorBody"];
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
                /** @description 同一订单同一 Idempotency-Key 但取消原因不同（code=409） */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["ErrorBody"];
                    };
                };
            };
        };
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/orders/{orderNo}/change-time": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        /**
         * 订单改期
         * @description 登录 + 本人订单 + Idempotency-Key。仅待支付/待取车订单可改；释放旧档期并锁定新档期，按当前价格与权益重算，收改期服务费；已支付订单自动补退差额；原合同作废。
         */
        put: {
            parameters: {
                query?: never;
                header: {
                    "Idempotency-Key": string;
                };
                path: {
                    orderNo: string;
                };
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["OrderChangeTimeReq"];
                };
            };
            responses: {
                /** @description 订单详情（code=0）或业务拒绝（code=5001）；正常改期带 idempotentReplay=false，无变化另带 unchanged=true */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["OrderDetailResponse"] | components["schemas"]["ErrorBody"];
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
                /** @description 同一订单同一 Idempotency-Key 但新起止时间不同（code=409） */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["ErrorBody"];
                    };
                };
            };
        };
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/orders/{orderNo}/renew": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        /**
         * 订单续租
         * @description 登录 + 本人订单 + Idempotency-Key。仅待取车(20)/租用中(30)可续；只为新增占用日计费并从钱包扣款，原合同作废。
         */
        put: {
            parameters: {
                query?: never;
                header: {
                    "Idempotency-Key": string;
                };
                path: {
                    orderNo: string;
                };
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["OrderRenewReq"];
                };
            };
            responses: {
                /** @description 订单详情（code=0）或业务拒绝（code=5001） */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["OrderDetailResponse"] | components["schemas"]["ErrorBody"];
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
                /** @description 同一订单同一 Idempotency-Key 但新还车时间不同（code=409） */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["ErrorBody"];
                    };
                };
            };
        };
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/orders/{orderNo}/renew/preview": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * 续租试算
         * @description 登录 + 本人订单；只读，不需要 Idempotency-Key。与续租共用校验与计价，并给出新增日期当前是否可订（不可订不是错误）。
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    orderNo: string;
                };
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["OrderRenewReq"];
                };
            };
            responses: {
                /** @description 续租试算（code=0）或业务拒绝（code=5001） */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["OrderRenewPreviewResponse"] | components["schemas"]["ErrorBody"];
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/wallet": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 我的钱包余额 */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 可用余额与冻结金额 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["WalletBalanceResponse"];
                    };
                };
                401: components["responses"]["Unauthorized"];
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/wallet/flows": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * 钱包流水
         * @description 按时间倒序（id DESC）；limit 缺省 20，夹到 1–50。
         */
        get: {
            parameters: {
                query?: {
                    limit?: number;
                };
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 流水数组；无数据时为 [] */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["WalletFlowListResponse"];
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/wallet/recharge": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * 模拟充值
         * @description 登录 + 必填请求头 Idempotency-Key；请求体可省略（金额缺失或 ≤0 返回 5001 金额必须大于 0）。同 key 同金额重放返回当前钱包，不同金额/类型 409。
         */
        post: {
            parameters: {
                query?: never;
                header: {
                    "Idempotency-Key": string;
                };
                path?: never;
                cookie?: never;
            };
            requestBody?: {
                content: {
                    "application/json": components["schemas"]["WalletAmountReq"];
                };
            };
            responses: {
                /** @description 当前钱包（code=0）或业务拒绝（code=5001 金额必须大于 0） */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["WalletBalanceResponse"] | components["schemas"]["ErrorBody"];
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
                /** @description 同一用户同一 Idempotency-Key 但金额或请求类型不同（code=409） */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["ErrorBody"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/wallet/withdraw": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * 模拟提现
         * @description 登录 + 必填请求头 Idempotency-Key；只扣可用余额（冻结不可提）。请求体可省略。
         */
        post: {
            parameters: {
                query?: never;
                header: {
                    "Idempotency-Key": string;
                };
                path?: never;
                cookie?: never;
            };
            requestBody?: {
                content: {
                    "application/json": components["schemas"]["WalletAmountReq"];
                };
            };
            responses: {
                /** @description 当前钱包（code=0）或业务拒绝（code=5001 金额必须大于 0 / 余额不足） */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["WalletBalanceResponse"] | components["schemas"]["ErrorBody"];
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
                /** @description 同一用户同一 Idempotency-Key 但金额或请求类型不同（code=409） */
                409: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["ErrorBody"];
                    };
                };
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/benefits/profile": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * 会员资料
         * @description 缺失会员行时首次访问补建 NORMAL；返回当前等级、成长值/积分、可用券数量、下一等级与等级进度。
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 会员资料 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["BenefitProfileResponse"];
                    };
                };
                401: components["responses"]["Unauthorized"];
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/benefits/ledger": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * 成长值/积分流水
         * @description 最近 200 条（id DESC）；只读，不补建会员行。
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 账本流水数组；无数据时为 [] */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["BenefitLedgerResponse"];
                    };
                };
                401: components["responses"]["Unauthorized"];
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/benefits/coupon-templates": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * 可领取优惠券模板
         * @description 仅上架模板，按 amount ASC, id ASC；含剩余库存与当前用户已领数量/是否可领。
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 券模板数组 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["BenefitCouponTemplatesResponse"];
                    };
                };
                401: components["responses"]["Unauthorized"];
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/benefits/coupons": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * 我的优惠券
         * @description 按 expire_time ASC, id DESC；可选 status 过滤（UNUSED/USED/EXPIRED，空白看全部），有效状态按查询时刻计算（UNUSED 且已过期视为 EXPIRED）。
         */
        get: {
            parameters: {
                query?: {
                    status?: "UNUSED" | "USED" | "EXPIRED";
                };
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 优惠券数组（code=0）或业务拒绝（code=5001 优惠券状态参数不正确） */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["BenefitCouponListResponse"] | components["schemas"]["ErrorBody"];
                    };
                };
                401: components["responses"]["Unauthorized"];
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/benefits/coupons/{templateId}/claim": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * 领取优惠券
         * @description 事务内锁模板行校验上架/每人限领/库存，扣减库存并生成 UNUSED 券（领取时 EnsureMember，失败整体回滚）。
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    templateId: number;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 已领取的券（code=0）或业务拒绝（code=5001） */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["BenefitClaimResponse"] | components["schemas"]["ErrorBody"];
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/fee-rules": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 费用规则列表（登录用户） */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 规则数组（含停用），按 rule_type, sort, id 排序 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["FeeRuleListResponse"];
                    };
                };
                401: components["responses"]["Unauthorized"];
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/admin/fee-rules": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 费用规则列表（管理员，与 /api/fee-rules 返回一致） */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 规则数组（含停用） */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["FeeRuleListResponse"];
                    };
                };
                401: components["responses"]["Unauthorized"];
                403: components["responses"]["Forbidden"];
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/admin/fee-rules/{id}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        /** 修改费用规则 */
        put: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    id: number;
                };
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["FeeRuleUpdateReq"];
                };
            };
            responses: {
                /** @description 更新后的规则（code=0）或业务失败（code=5001） */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["FeeRuleUpdateResponse"] | components["schemas"]["ErrorBody"];
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
                403: components["responses"]["Forbidden"];
            };
        };
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/uploads/inspection-photo": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * 上传检查照片到暂存区
         * @description 仅租客本人且订单处于租用中(30)可上传；按文件头校验 JPG/PNG/WEBP，单张 ≤ 8MB；请求体 ≤ 12MB、单文件 ≤ 10MB。
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody: {
                content: {
                    "multipart/form-data": {
                        orderNo: string;
                        /**
                         * @default OTHER
                         * @enum {string}
                         */
                        category?: "BODY" | "INTERIOR" | "DASHBOARD" | "ENERGY" | "DAMAGE" | "OTHER";
                        /** Format: binary */
                        file: string;
                    };
                };
            };
            responses: {
                /** @description 上传结果（code=0）或业务/配额失败（code=4001/429/5001） */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["InspectionUploadResponse"] | components["schemas"]["ErrorBody"];
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
                429: components["responses"]["TooManyRequests"];
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/orders/{orderNo}/inspections": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * 提交还车检查单
         * @description 正常单自动通过并结算（30→40→50）；有车损或脏污的异常单转待审核（30→40→90）。
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    orderNo: string;
                };
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["InspectionSubmitReq"];
                };
            };
            responses: {
                /** @description 检查单详情 + abnormal/autoSettled（code=0）或业务错误（code=4001/5001） */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["InspectionSubmitResponse"] | components["schemas"]["ErrorBody"];
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/orders/{orderNo}/inspections/latest": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * 当前订单最近一次检查单
         * @description 从未提交过时 data 为空（响应省略 data 键）。
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    orderNo: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 检查单详情或空响应 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["InspectionDetailResponse"] | components["schemas"]["OkNoData"];
                    };
                };
                401: components["responses"]["Unauthorized"];
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/merchant/inspections/pending": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * 车商待审核检查单
         * @description 本车商订单下全部 PENDING 检查单，按 id 升序；账号无车商资料时返回 []。
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 检查单数组 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["InspectionListResponse"];
                    };
                };
                401: components["responses"]["Unauthorized"];
                403: components["responses"]["Forbidden"];
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/merchant/inspections/order/{orderNo}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 车商查看订单检查单历史 */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    orderNo: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 检查单数组（按 id 倒序） */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["InspectionListResponse"];
                    };
                };
                401: components["responses"]["Unauthorized"];
                403: components["responses"]["Forbidden"];
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/merchant/inspections/{id}/review": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 车商审核异常还车检查单 */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    id: number;
                };
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["InspectionReviewReq"];
                };
            };
            responses: {
                /** @description 更新后的检查单详情（code=0）或业务/参数错误（code=4001/5001） */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["InspectionDetailResponse"] | components["schemas"]["ErrorBody"];
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
                403: components["responses"]["Forbidden"];
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/admin/inspections/pending": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 管理员查看全部待审核检查单 */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 检查单数组（按 id 升序） */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["InspectionListResponse"];
                    };
                };
                401: components["responses"]["Unauthorized"];
                403: components["responses"]["Forbidden"];
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/admin/inspections/order/{orderNo}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 管理员查看订单检查单历史 */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    orderNo: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 检查单数组（按 id 倒序） */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["InspectionListResponse"];
                    };
                };
                401: components["responses"]["Unauthorized"];
                403: components["responses"]["Forbidden"];
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/inspections/photos/{photoId}/file": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * 读取检查照片原图
         * @description 仅订单租客本人、所属车商或管理员可访问；成功返回二进制图片，失败返回 JSON 响应包。
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    photoId: number;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 图片二进制（成功）或 JSON 业务错误（code=4001/5001） */
                200: {
                    headers: {
                        /** @description inline; filename*=UTF-8''<原始文件名> */
                        "Content-Disposition"?: string;
                        /** @example private, no-store */
                        "Cache-Control"?: string;
                        [name: string]: unknown;
                    };
                    content: {
                        "image/jpeg": string;
                        "image/png": string;
                        "image/webp": string;
                        "application/json": components["schemas"]["ErrorBody"];
                    };
                };
                401: components["responses"]["Unauthorized"];
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/admin/inspections/{id}/review": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 管理员审核异常还车检查单 */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    id: number;
                };
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["InspectionReviewReq"];
                };
            };
            responses: {
                /** @description 更新后的检查单详情（code=0）或业务/参数错误（code=4001/5001） */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["InspectionDetailResponse"] | components["schemas"]["ErrorBody"];
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
                403: components["responses"]["Forbidden"];
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/orders/{orderNo}/contract": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 当前合同（首次访问生成并归档 PDF） */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    orderNo: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: components["schemas"]["ContractResponse"];
                        };
                    };
                };
                401: components["responses"]["Unauthorized"];
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/orders/{orderNo}/contracts": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 合同版本历史 */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    orderNo: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: components["schemas"]["ContractListResponse"];
                        };
                    };
                };
                401: components["responses"]["Unauthorized"];
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/orders/{orderNo}/contracts/{contractId}/file": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 下载合同 PDF */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    orderNo: string;
                    contractId: number;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description PDF 文件 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/pdf": string;
                    };
                };
                401: components["responses"]["Unauthorized"];
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/orders/{orderNo}/contract/verify": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 校验合同文件与签名摘要 */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    orderNo: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: components["schemas"]["ContractVerifyResponse"];
                        };
                    };
                };
                401: components["responses"]["Unauthorized"];
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/orders/{orderNo}/contract/sign": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 签署合同 */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    orderNo: string;
                };
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["ContractSignReq"];
                };
            };
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: components["schemas"]["ContractResponse"];
                        };
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/admin/orders/{orderNo}/contracts": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 管理端查看订单合同版本 */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    orderNo: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: components["schemas"]["ContractListResponse"];
                        };
                    };
                };
                401: components["responses"]["Unauthorized"];
                403: components["responses"]["Forbidden"];
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/admin/orders/{orderNo}/contracts/{contractId}/file": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 管理端下载合同 PDF */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    orderNo: string;
                    contractId: number;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description PDF 文件 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/pdf": string;
                    };
                };
                401: components["responses"]["Unauthorized"];
                403: components["responses"]["Forbidden"];
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/merchant/apply": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 提交/重新提交入驻申请 */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["MerchantApplyReq"];
                };
            };
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: unknown;
                        };
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/merchant/profile": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 我的车商资料与网点 */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: components["schemas"]["MerchantProfileResponse"];
                        };
                    };
                };
                401: components["responses"]["Unauthorized"];
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/merchant/dashboard": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 车商工作台统计 */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: components["schemas"]["MerchantDashboardResponse"];
                        };
                    };
                };
                401: components["responses"]["Unauthorized"];
                403: components["responses"]["Forbidden"];
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/merchant/cars": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 我的车辆（分页） */
        get: {
            parameters: {
                query?: {
                    page?: number;
                    size?: number;
                    status?: number;
                    keyword?: string;
                };
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: components["schemas"]["MerchantCarPageResponse"];
                        };
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
                403: components["responses"]["Forbidden"];
            };
        };
        put?: never;
        /** 发布车辆 */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["MerchantCarReq"];
                };
            };
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: unknown;
                        };
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
                403: components["responses"]["Forbidden"];
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/merchant/cars/{id}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 车辆完整信息 */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    id: number;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: unknown;
                        };
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
                403: components["responses"]["Forbidden"];
            };
        };
        /** 编辑车辆（需重新审核） */
        put: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    id: number;
                };
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["MerchantCarReq"];
                };
            };
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: unknown;
                        };
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
                403: components["responses"]["Forbidden"];
            };
        };
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/merchant/cars/{id}/status": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        /** 上架/下架/维护 */
        put: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    id: number;
                };
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": Record<string, never>;
                };
            };
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: unknown;
                        };
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
                403: components["responses"]["Forbidden"];
            };
        };
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/merchant/cars/{id}/calendar": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 批量设置日历 */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    id: number;
                };
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": Record<string, never>;
                };
            };
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: unknown;
                        };
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
                403: components["responses"]["Forbidden"];
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/merchant/orders": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 车商订单列表（分页） */
        get: {
            parameters: {
                query?: {
                    page?: number;
                    size?: number;
                    status?: number;
                    keyword?: string;
                };
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: components["schemas"]["MerchantOrderPageResponse"];
                        };
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
                403: components["responses"]["Forbidden"];
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/merchant/orders/{orderNo}/pickup": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        /** 取车核销 */
        put: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    orderNo: string;
                };
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": Record<string, never>;
                };
            };
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: unknown;
                        };
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
                403: components["responses"]["Forbidden"];
            };
        };
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/merchant/orders/{orderNo}/return": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        /** 还车接口（死接口，必然返回业务错误） */
        put: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    orderNo: string;
                };
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": Record<string, never>;
                };
            };
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: unknown;
                        };
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
                403: components["responses"]["Forbidden"];
            };
        };
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/merchant/appointments": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 预约列表（分页） */
        get: {
            parameters: {
                query?: {
                    page?: number;
                    size?: number;
                    status?: number;
                };
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: components["schemas"]["MerchantAppointmentPageResponse"];
                        };
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
                403: components["responses"]["Forbidden"];
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/merchant/appointments/{id}/status": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        /** 处理预约 */
        put: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    id: number;
                };
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": Record<string, never>;
                };
            };
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: unknown;
                        };
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
                403: components["responses"]["Forbidden"];
            };
        };
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/merchant/ai/description": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** AI 生成车辆文案 */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": Record<string, never>;
                };
            };
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: unknown;
                        };
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
                403: components["responses"]["Forbidden"];
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/admin/dashboard/overview": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 总览指标 */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: unknown;
                        };
                    };
                };
                401: components["responses"]["Unauthorized"];
                403: components["responses"]["Forbidden"];
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/admin/dashboard/trend": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 订单与收入趋势 */
        get: {
            parameters: {
                query?: {
                    days?: number;
                };
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: unknown;
                        };
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
                403: components["responses"]["Forbidden"];
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/admin/dashboard/category": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 车型分布 */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: unknown;
                        };
                    };
                };
                401: components["responses"]["Unauthorized"];
                403: components["responses"]["Forbidden"];
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/admin/dashboard/city": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 城市分布 */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: unknown;
                        };
                    };
                };
                401: components["responses"]["Unauthorized"];
                403: components["responses"]["Forbidden"];
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/admin/dashboard/ai": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** AI 调用统计 */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: unknown;
                        };
                    };
                };
                401: components["responses"]["Unauthorized"];
                403: components["responses"]["Forbidden"];
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/admin/merchants": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 车商列表 */
        get: {
            parameters: {
                query?: {
                    page?: number;
                    size?: number;
                    auditStatus?: number;
                };
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: components["schemas"]["AdminPageResponse"];
                        };
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
                403: components["responses"]["Forbidden"];
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/admin/merchants/{id}/audit": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        /** 审核车商 */
        put: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    id: number;
                };
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["AdminAuditReq"];
                };
            };
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: unknown;
                        };
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
                403: components["responses"]["Forbidden"];
            };
        };
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/admin/cars": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 车辆列表 */
        get: {
            parameters: {
                query?: {
                    page?: number;
                    size?: number;
                    auditStatus?: number;
                    keyword?: string;
                };
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: components["schemas"]["AdminPageResponse"];
                        };
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
                403: components["responses"]["Forbidden"];
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/admin/cars/{id}/audit": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        /** 审核车辆 */
        put: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    id: number;
                };
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["AdminAuditReq"];
                };
            };
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: unknown;
                        };
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
                403: components["responses"]["Forbidden"];
            };
        };
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/admin/orders": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 订单监管列表 */
        get: {
            parameters: {
                query?: {
                    page?: number;
                    size?: number;
                    status?: number;
                    keyword?: string;
                };
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: components["schemas"]["AdminPageResponse"];
                        };
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
                403: components["responses"]["Forbidden"];
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/admin/orders/{orderNo}/refund": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        /** 全额退款 */
        put: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    orderNo: string;
                };
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["AdminRefundReq"];
                };
            };
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: components["schemas"]["OrderDetailResponse"];
                        };
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
                403: components["responses"]["Forbidden"];
            };
        };
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/admin/users": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 用户列表 */
        get: {
            parameters: {
                query?: {
                    page?: number;
                    size?: number;
                    role?: string;
                    keyword?: string;
                };
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: components["schemas"]["AdminPageResponse"];
                        };
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
                403: components["responses"]["Forbidden"];
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/admin/users/{id}/status": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        /** 禁用/启用用户 */
        put: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    id: number;
                };
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": Record<string, never>;
                };
            };
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: unknown;
                        };
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
                403: components["responses"]["Forbidden"];
            };
        };
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/admin/users/{id}/password": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        /** 重置密码 */
        put: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    id: number;
                };
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["AdminPasswordReq"];
                };
            };
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: unknown;
                        };
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
                403: components["responses"]["Forbidden"];
            };
        };
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/admin/kb/docs": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 知识库文档列表 */
        get: {
            parameters: {
                query?: {
                    page?: number;
                    size?: number;
                    stage?: string;
                };
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: components["schemas"]["KBDocPageResponse"];
                        };
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
                403: components["responses"]["Forbidden"];
            };
        };
        put?: never;
        /** 新建文本文档（异步入库） */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["KBCreateDocReq"];
                };
            };
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: components["schemas"]["KBCreatedResponse"];
                        };
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
                403: components["responses"]["Forbidden"];
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/admin/kb/docs/file": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * 上传文件文档（异步入库）
         * @description multipart/form-data；file ≤ 8MB（.pdf/.docx/.md/.txt，按文件头校验），可选 title/category/version/effectiveFrom/effectiveTo。
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody: {
                content: {
                    "multipart/form-data": {
                        /** Format: binary */
                        file: string;
                        title?: string;
                        category?: string;
                        version?: string;
                        /** Format: date */
                        effectiveFrom?: string;
                        /** Format: date */
                        effectiveTo?: string;
                    };
                };
            };
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": components["schemas"]["KBUploadResponse"];
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
                403: components["responses"]["Forbidden"];
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/admin/kb/docs/{docId}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        /** 修改文档元数据/正文 */
        put: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    docId: number;
                };
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["KBUpdateDocReq"];
                };
            };
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: components["schemas"]["KBUpdatedResponse"];
                        };
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
                403: components["responses"]["Forbidden"];
            };
        };
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/admin/kb/{docId}/rebuild": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 重建单篇文档 */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    docId: number;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: components["schemas"]["KBCreatedResponse"];
                        };
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
                403: components["responses"]["Forbidden"];
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/admin/kb/rebuild": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 全量重建知识库 */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: components["schemas"]["KBRebuildAllResponse"];
                        };
                    };
                };
                401: components["responses"]["Unauthorized"];
                403: components["responses"]["Forbidden"];
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/admin/kb/search-test": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 召回测试 */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["KBSearchTestReq"];
                };
            };
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: components["schemas"]["KBSearchTestResponse"];
                        };
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
                403: components["responses"]["Forbidden"];
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/admin/kb/{docId}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        post?: never;
        /** 删除文档 */
        delete: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    docId: number;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: components["schemas"]["KBDeleteResponse"];
                        };
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
                403: components["responses"]["Forbidden"];
            };
        };
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/admin/kb/jobs": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 索引任务列表 */
        get: {
            parameters: {
                query?: {
                    page?: number;
                    size?: number;
                    status?: "PENDING" | "RUNNING" | "SUCCESS" | "FAILED";
                    docId?: number;
                };
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: components["schemas"]["KBJobPageResponse"];
                        };
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
                403: components["responses"]["Forbidden"];
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/admin/kb/jobs/{jobId}/retry": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 重试失败任务 */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    jobId: number;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: unknown;
                        };
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
                403: components["responses"]["Forbidden"];
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/admin/kb/evaluate": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /** 检索评测 */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["KBEvaluateReq"];
                };
            };
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: components["schemas"]["KBEvaluateResponse"];
                        };
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
                403: components["responses"]["Forbidden"];
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/admin/kb/retrieval-logs": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 检索日志 */
        get: {
            parameters: {
                query?: {
                    page?: number;
                    size?: number;
                    webFallback?: number;
                    sessionId?: string;
                };
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: components["schemas"]["KBRetrievalLogPageResponse"];
                        };
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
                403: components["responses"]["Forbidden"];
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/admin/config": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 系统配置列表 */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: unknown;
                        };
                    };
                };
                401: components["responses"]["Unauthorized"];
                403: components["responses"]["Forbidden"];
            };
        };
        /** 修改配置 */
        put: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["AdminConfigReq"];
                };
            };
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: unknown;
                        };
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
                403: components["responses"]["Forbidden"];
            };
        };
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/admin/stores": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 网点列表 */
        get: {
            parameters: {
                query?: {
                    page?: number;
                    size?: number;
                };
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: components["schemas"]["AdminPageResponse"];
                        };
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
                403: components["responses"]["Forbidden"];
            };
        };
        put?: never;
        /** 新建网点 */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["AdminStoreReq"];
                };
            };
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: unknown;
                        };
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
                403: components["responses"]["Forbidden"];
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/admin/stores/{id}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        /** 修改网点 */
        put: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    id: number;
                };
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["AdminStoreReq"];
                };
            };
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: unknown;
                        };
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
                403: components["responses"]["Forbidden"];
            };
        };
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/ai/chat/stream": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * 流式对话（SSE）
         * @description SSE 事件：meta、delta、tool、retrieval、sources、done、error；客户端断开即取消上游。
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["AIChatStreamReq"];
                };
            };
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "text/event-stream": string;
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/ai/sessions": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * 我的 AI 会话列表
         * @description 按 update_time 倒序，返回最近会话。
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: unknown;
                        };
                    };
                };
                401: components["responses"]["Unauthorized"];
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/ai/sessions/{sessionId}/messages": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /** 会话消息列表 */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    sessionId: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: unknown;
                        };
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/api/ai/sessions/{sessionId}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        post?: never;
        /** 删除会话 */
        delete: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    sessionId: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: unknown;
                        };
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
            };
        };
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/internal/kb/chunks": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * 按 id/docId/level 取知识库分块
         * @description 内部 JWT 鉴权（scope=kb_admin 或 chat）；Python 回调专用。
         */
        get: {
            parameters: {
                query?: {
                    ids?: string;
                    docId?: number;
                    level?: string;
                };
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: unknown;
                        };
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/internal/kb/docs/{docId}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * 知识库文档元数据
         * @description 内部 JWT 鉴权（scope=kb_admin 或 chat）；Python 回调专用。
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    docId: number;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: unknown;
                        };
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/internal/kb/docs/{docId}/file": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * 下载知识库原始文件
         * @description 内部 JWT 鉴权（scope=kb_admin 或 chat）；Python 回调专用。
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    docId: number;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 原始文件二进制 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/octet-stream": string;
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/internal/kb/docs/{docId}/chunks": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        /**
         * 整体替换文档分块
         * @description 内部 JWT 鉴权（scope=kb_admin 或 chat）；Python 回调专用。
         */
        put: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    docId: number;
                };
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["InternalKBPutChunksReq"];
                };
            };
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: unknown;
                        };
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
            };
        };
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/internal/kb/jobs/{jobId}/progress": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * 上报入库进度
         * @description 内部 JWT 鉴权（scope=kb_admin 或 chat）；Python 回调专用。
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    jobId: number;
                };
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": Record<string, never>;
                };
            };
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: unknown;
                        };
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/internal/ai/retrieval-log": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * 写入检索日志
         * @description 内部 JWT 鉴权（scope=kb_admin 或 chat）；Python 回调专用。
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["InternalRetrievalLogReq"];
                };
            };
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: unknown;
                        };
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/internal/cars/available": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * AI 工具：可租车辆查询
         * @description 内部 JWT 鉴权（scope=kb_admin 或 chat）；Python 回调专用。
         */
        get: {
            parameters: {
                query?: {
                    cityCode?: string;
                    startDate?: string;
                    endDate?: string;
                    brandId?: number;
                    category?: number;
                    seats?: number;
                    gearbox?: number;
                    energy?: number;
                    maxPrice?: string;
                    minPrice?: string;
                    keyword?: string;
                    sort?: string;
                    limit?: number;
                };
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: unknown;
                        };
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/internal/cars/{id}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * AI 工具：车辆详情
         * @description 内部 JWT 鉴权（scope=kb_admin 或 chat）；Python 回调专用。
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    id: number;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: unknown;
                        };
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/internal/orders": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * AI 工具：我的订单
         * @description 内部 JWT 鉴权（scope=kb_admin 或 chat）；Python 回调专用。
         */
        get: {
            parameters: {
                query?: {
                    status?: number;
                    limit?: number;
                };
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: unknown;
                        };
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/internal/orders/{orderNo}": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * AI 工具：订单详情
         * @description 内部 JWT 鉴权（scope=kb_admin 或 chat）；Python 回调专用。
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path: {
                    orderNo: string;
                };
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: unknown;
                        };
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/internal/wallet": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        /**
         * AI 工具：我的钱包
         * @description 内部 JWT 鉴权（scope=kb_admin 或 chat）；Python 回调专用。
         */
        get: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody?: never;
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: unknown;
                        };
                    };
                };
                401: components["responses"]["Unauthorized"];
            };
        };
        put?: never;
        post?: never;
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/internal/ai/session-turn": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * 写入助手回复（幂等）
         * @description 内部 JWT 鉴权（scope=kb_admin 或 chat）；Python 回调专用。
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["InternalSessionTurnReq"];
                };
            };
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: unknown;
                        };
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
    "/internal/ai/tool-log": {
        parameters: {
            query?: never;
            header?: never;
            path?: never;
            cookie?: never;
        };
        get?: never;
        put?: never;
        /**
         * 写入工具调用日志
         * @description 内部 JWT 鉴权（scope=kb_admin 或 chat）；Python 回调专用。
         */
        post: {
            parameters: {
                query?: never;
                header?: never;
                path?: never;
                cookie?: never;
            };
            requestBody: {
                content: {
                    "application/json": components["schemas"]["InternalToolLogReq"];
                };
            };
            responses: {
                /** @description 成功 */
                200: {
                    headers: {
                        [name: string]: unknown;
                    };
                    content: {
                        "application/json": {
                            /** @example 0 */
                            code: number;
                            /** @example ok */
                            msg: string;
                            data: unknown;
                        };
                    };
                };
                400: components["responses"]["BadRequest"];
                401: components["responses"]["Unauthorized"];
            };
        };
        delete?: never;
        options?: never;
        head?: never;
        patch?: never;
        trace?: never;
    };
}
export type webhooks = Record<string, never>;
export interface components {
    schemas: {
        LoginReq: {
            /** @description 非空白；区分大小写 */
            username: string;
            /** @description 非空白；UTF-8 超过 72 字节时按口令错误处理 */
            password: string;
        };
        RegisterReq: {
            /** @description 非空白，4–20 个 UTF-16 代码单元 */
            username: string;
            /** @description 非空白，8–32 位，同时包含字母和数字；UTF-8 不超过 72 字节 */
            password: string;
            /** @description 可空；空白时回落为 username */
            nickname?: string | null;
            /** @description 可空或空串；非空须为 11 位大陆手机号 */
            phone?: string | null;
        };
        TokenPayload: {
            /** @description 用户 JWT（HS256，载荷含 sub/username/role/tv/iat/exp，有效期 7200 秒） */
            token: string;
            /** Format: int64 */
            userId: number;
            username: string;
            /** @description 为 NULL 时不输出该键 */
            nickname?: string | null;
            /** @enum {string} */
            role: "CUSTOMER" | "MERCHANT" | "ADMIN";
        };
        TokenResponse: {
            /** @example 0 */
            code: number;
            /** @example ok */
            msg: string;
            data: components["schemas"]["TokenPayload"];
        };
        MeData: {
            /** Format: int64 */
            id: number;
            username: string;
            nickname?: string | null;
            phone?: string | null;
            avatar?: string | null;
            /** @enum {string} */
            role: "CUSTOMER" | "MERCHANT" | "ADMIN";
            /** @description 实名认证状态：0 未提交、1 待审、2 通过、3 驳回 */
            authStatus: number;
        };
        MeResponse: {
            /** @example 0 */
            code: number;
            /** @example ok */
            msg: string;
            data: components["schemas"]["MeData"];
        };
        ErrorBody: {
            code: number;
            msg: string;
        };
        HealthData: {
            /** @enum {string} */
            status: "UP" | "DOWN";
            /** @example car-rental-backend */
            service: string;
            checks: {
                /** @enum {string} */
                database: "UP" | "DOWN";
                /** @enum {string} */
                redis: "UP" | "DOWN";
            };
        };
        HealthResponse: {
            /** @example 0 */
            code: number;
            /** @example ok */
            msg: string;
            data: components["schemas"]["HealthData"];
        };
        ConfigResponse: {
            code: number;
            msg: string;
            data: {
                [key: string]: string;
            };
        };
        Brand: {
            /** Format: int64 */
            id: number;
            name: string;
            /** @description 为 NULL 时不输出该键 */
            logo?: string | null;
            /** @description 为 NULL 时不输出该键 */
            initial?: string | null;
        };
        Store: {
            /** Format: int64 */
            id: number;
            name: string;
            cityCode: string;
            address?: string | null;
            /** @description DECIMAL(10,6) 保留 6 位小数，为 NULL 时不输出该键 */
            lng?: number | null;
            /** @description DECIMAL(10,6) 保留 6 位小数，为 NULL 时不输出该键 */
            lat?: number | null;
            phone?: string | null;
            /** @description 1 支持异地还车，0 不支持 */
            supportReturn: number;
        };
        InsurancePackage: {
            /** Format: int64 */
            id: number;
            name: string;
            /** @description DECIMAL(10,2) 保留 2 位小数，JSON 数字 */
            price: number;
            coverage?: string | null;
        };
        Region: {
            code: string;
            name: string;
            shortName: string;
            cities: components["schemas"]["RegionCity"][];
        };
        RegionCity: {
            code: string;
            name: string;
            shortName: string;
        };
        ErrorBodyWithNullData: {
            code: number;
            msg: string;
            data: unknown;
        };
        CarItem: {
            /** Format: int64 */
            id: number;
            title: string;
            /** @description 为 NULL 时省略键；空串输出 "" */
            coverImg?: string | null;
            /** @description DECIMAL(10 */
            dayPrice: number;
            /** @description DECIMAL(10 */
            deposit: number;
            seatNum?: number | null;
            gearbox?: number | null;
            energy?: number | null;
            category?: number | null;
            tags?: string | null;
            /** @description DECIMAL(2 */
            score?: number | null;
            rentCount?: number | null;
            cityCode: string;
            /** @description 网点不存在时为 NULL 并省略键 */
            storeName?: string | null;
        };
        CarSearchResponse: {
            /** @example 0 */
            code: number;
            /** @example ok */
            msg: string;
            data: {
                records: components["schemas"]["CarItem"][];
                /** Format: int64 */
                total: number;
                /** Format: int64 */
                page: number;
                /** Format: int64 */
                size: number;
            };
        };
        /** @description 不含 plateNo、status、auditStatus、auditRemark 与车图集。 */
        CarDetail: {
            /** Format: int64 */
            id: number;
            title: string;
            coverImg?: string | null;
            dayPrice: number;
            deposit: number;
            seatNum?: number | null;
            gearbox?: number | null;
            energy?: number | null;
            category?: number | null;
            tags?: string | null;
            displacement?: string | null;
            mileage?: number | null;
            description?: string | null;
            score?: number | null;
            rentCount?: number | null;
            /** Format: int64 */
            merchantId: number;
            /** Format: int64 */
            storeId: number;
            cityCode: string;
            /** Format: int64 */
            brandId?: number | null;
            /** Format: int64 */
            seriesId?: number | null;
            /** Format: date */
            registerDate?: string | null;
            /** Format: date */
            insuranceExpire?: string | null;
            /** Format: date */
            inspectExpire?: string | null;
            storeName?: string | null;
            storeAddress?: string | null;
        };
        CarDetailResponse: {
            /** @example 0 */
            code: number;
            /** @example ok */
            msg: string;
            data: components["schemas"]["CarDetail"];
        };
        CalendarDay: {
            /** Format: date */
            bizDate: string;
            /** @description 0 可租 1 已租 2 锁定 3 维护 */
            status: number;
            /** @description 两位小数 JSON 数字 */
            price: number;
        };
        CalendarResponse: {
            /** @example 0 */
            code: number;
            /** @example ok */
            msg: string;
            data: components["schemas"]["CalendarDay"][];
        };
        FavoriteToggleResponse: {
            /** @example 0 */
            code: number;
            /** @example ok */
            msg: string;
            data: {
                /** @description 调用之后的状态：true 已收藏，false 未收藏 */
                favorited: boolean;
            };
        };
        FavoriteItem: {
            /** Format: int64 */
            carId: number;
            /**
             * @description 收藏时间，格式 yyyy-MM-dd'T'HH:mm:ss（无时区）
             * @example 2026-12-18T21:30:05
             */
            createTime: string;
            title: string;
            coverImg?: string | null;
            /** @description DECIMAL(10 */
            dayPrice: number;
            /** @description DECIMAL(10 */
            deposit: number;
            seatNum?: number | null;
            /** @description 1 经济 / 2 舒适 / 3 豪华 / 4 SUV / 5 MPV / 6 新能源 */
            category?: number | null;
            tags?: string | null;
            /** @description DECIMAL(2 */
            score?: number | null;
            cityCode: string;
        };
        FavoriteListResponse: {
            /** @example 0 */
            code: number;
            /** @example ok */
            msg: string;
            data: components["schemas"]["FavoriteItem"][];
        };
        AppointmentCreateReq: {
            /** Format: int64 */
            carId: number;
            /**
             * Format: int64
             * @description 缺省或 null 时取车辆所属网点
             */
            storeId?: number | null;
            /**
             * @description ISO 本地时间 yyyy-MM-dd'T'HH:mm:ss，必须晚于当前时间
             * @example 2026-12-21T14:00:00
             */
            appointTime: string;
            /** @description 1 到店看车（缺省），2 上门试驾 */
            type?: number | null;
            remark?: string | null;
        };
        AppointmentCreateResponse: {
            /** @example 0 */
            code: number;
            /** @example ok */
            msg: string;
            data: {
                /** Format: int64 */
                id: number;
                /**
                 * @description 固定为 0（待确认）
                 * @example 0
                 */
                status: number;
            };
        };
        AppointmentItem: {
            /** Format: int64 */
            id: number;
            /** Format: int64 */
            carId: number;
            carTitle: string;
            coverImg?: string | null;
            /** Format: int64 */
            storeId?: number | null;
            storeName?: string | null;
            /** @example 2026-12-21T14:00:00 */
            appointTime: string;
            /** @description 1 到店看车 / 2 上门试驾 */
            type: number;
            /** @description 0 待确认 / 1 已确认 / 2 已完成 / 3 已取消 */
            status: number;
            remark?: string | null;
            /** @example 2026-12-19T20:12:33 */
            createTime: string;
        };
        AppointmentListResponse: {
            /** @example 0 */
            code: number;
            /** @example ok */
            msg: string;
            data: components["schemas"]["AppointmentItem"][];
        };
        RecommendCard: {
            /** Format: int64 */
            id: number;
            title: string;
            coverImg?: string | null;
            /** @description DECIMAL(10 */
            dayPrice: number;
            /** @description DECIMAL(10 */
            deposit: number;
            seatNum?: number | null;
            /** @description 1 经济 / 2 舒适 / 3 豪华 / 4 SUV / 5 MPV / 6 新能源 */
            category?: number | null;
            tags?: string | null;
            /** @description 车辆评分（DECIMAL(2,1) 一位小数，如 4.8）或协同过滤推荐分（Java Double 形态，如 37.25、3.0） */
            score?: number | null;
            cityCode: string;
            /** @description 仅首页接口返回：和你口味相近的用户也在看 / 近期热门车型 */
            reason?: string;
        };
        RecommendListResponse: {
            /** @example 0 */
            code: number;
            /** @example ok */
            msg: string;
            data: components["schemas"]["RecommendCard"][];
        };
        ReviewSubmitReq: {
            /** @description 1–5 的整数 */
            score: number;
            /** @description 评价内容（提交前 trim，≤1000 字） */
            content?: string | null;
            /** @description 图片路径，逗号分隔 */
            images?: string | null;
        };
        ReviewSubmitResponse: {
            /** @example 0 */
            code: number;
            /** @example ok */
            msg: string;
            data: {
                orderNo: string;
                score: number;
                /** @description 提交后车辆最新平均分（DECIMAL(2 */
                carScore: number;
            };
        };
        ReviewItem: {
            /** Format: int64 */
            id: number;
            score: number;
            content?: string | null;
            images?: string | null;
            reply?: string | null;
            /** @example 2026-12-18T19:02:10 */
            createTime: string;
            nickname: string;
        };
        ReviewListResponse: {
            /** @example 0 */
            code: number;
            /** @example ok */
            msg: string;
            data: {
                records: components["schemas"]["ReviewItem"][];
                total: number;
                page: number;
                size: number;
            };
        };
        SimpleOKResponse: {
            /** @example 0 */
            code: number;
            /** @example ok */
            msg: string;
        };
        OrderCreateReq: {
            /** Format: int64 */
            carId: number;
            /**
             * Format: date-time
             * @description ISO 本地时间 yyyy-MM-dd'T'HH:mm[:ss]
             */
            startTime: string;
            /** Format: date-time */
            endTime: string;
            /** Format: int64 */
            insuranceId?: number | null;
            /** Format: int64 */
            returnStoreId?: number | null;
            /** Format: int64 */
            couponId?: number | null;
        };
        OrderPayReq: {
            /** @description 请求体缺省时取 1；请求体存在但该字段缺省/null 取 0 */
            payType?: number | null;
        };
        OrderCancelReq: {
            /** @description 按 UTF-16 码元计数；缺省/null 写入“用户取消”，空白写入“用户取消订单” */
            reason?: string | null;
        };
        OrderChangeTimeReq: {
            /** Format: date-time */
            startTime: string;
            /** Format: date-time */
            endTime: string;
        };
        OrderRenewReq: {
            /** Format: date-time */
            endTime: string;
        };
        OrderPreview: {
            /** Format: int64 */
            carId: number;
            carTitle: string;
            days: number;
            dayPrice: number;
            rentAmount: number;
            insuranceAmount: number;
            oneWayFee: number;
            discountAmount: number;
            depositAmount: number;
            totalAmount: number;
            memberLevel: string;
            memberLevelName: string;
            memberDiscount: number;
            couponDiscount: number;
            /** Format: int64 */
            userCouponId?: number;
            couponName?: string;
        };
        OrderPreviewResponse: {
            /** @example 0 */
            code: number;
            /** @example ok */
            msg: string;
            data: components["schemas"]["OrderPreview"];
        };
        OrderTimelineItem: {
            fromStatus?: number;
            toStatus: number;
            /** @enum {string} */
            operatorType?: "USER" | "MERCHANT" | "ADMIN" | "SYSTEM";
            reason?: string;
            /** @example 2026-12-19T22:30:45 */
            createTime?: string;
        };
        OrderDetail: {
            /** @example RO20261219223045486217 */
            orderNo: string;
            /** Format: int64 */
            carId: number;
            carTitle?: string;
            /** Format: int64 */
            storeId: number;
            /** Format: int64 */
            returnStoreId?: number;
            /** @example 2026-12-25T10:00:00 */
            startTime: string;
            /** @example 2026-12-28T10:00:00 */
            endTime: string;
            rentDays: number;
            dayPrice: number;
            rentAmount: number;
            insuranceAmount?: number;
            oneWayFee?: number;
            discountAmount?: number;
            depositAmount?: number;
            totalAmount: number;
            paidAmount?: number;
            changeFee: number;
            cancelFee: number;
            lateFee: number;
            cleaningFee: number;
            energyFee: number;
            earlyRefund: number;
            extraFee: number;
            depositDeducted: number;
            settledAmount?: number;
            refundAmount?: number;
            settledTime?: string;
            settlementNote?: string;
            memberLevel?: string;
            memberDiscount: number;
            couponDiscount: number;
            couponName?: string;
            /** Format: int64 */
            userCouponId?: number;
            growthEarned?: number;
            pointsEarned?: number;
            /** @description 10 待支付 20 待取车 30 租用中 40 待还车 50 已完成 60 已取消 70 退款中 80 已退款 90 异常 */
            status: number;
            statusLabel: string;
            payTime?: string;
            payType?: number;
            pickupTime?: string;
            pickupMileage?: number;
            pickupEnergy?: number;
            returnTime?: string;
            returnMileage?: number;
            remark?: string;
            cancelReason?: string;
            createTime?: string;
            timeline: components["schemas"]["OrderTimelineItem"][];
            idempotentReplay?: boolean;
            unchanged?: boolean;
        };
        OrderDetailResponse: {
            /** @example 0 */
            code: number;
            /** @example ok */
            msg: string;
            data: components["schemas"]["OrderDetail"];
        };
        OrderListItem: {
            /** Format: int64 */
            id: number;
            orderNo: string;
            /** Format: int64 */
            userId: number;
            /** Format: int64 */
            merchantId: number;
            /** Format: int64 */
            carId: number;
            carTitle?: string;
            /** Format: int64 */
            storeId: number;
            /** Format: int64 */
            returnStoreId?: number;
            startTime: string;
            endTime: string;
            rentDays: number;
            dayPrice: number;
            rentAmount: number;
            insuranceAmount?: number;
            oneWayFee?: number;
            discountAmount?: number;
            depositAmount?: number;
            totalAmount: number;
            status: number;
            payTime?: string;
            payType?: number;
            payNo?: string;
            pickupTime?: string;
            pickupMileage?: number;
            pickupEnergy?: number;
            returnTime?: string;
            returnMileage?: number;
            cancelReason?: string;
            remark?: string;
            createTime?: string;
            paidAmount?: number;
            changeFee?: number;
            cancelFee?: number;
            lateFee?: number;
            earlyRefund?: number;
            cleaningFee?: number;
            energyFee?: number;
            extraFee?: number;
            depositDeducted?: number;
            settledAmount?: number;
            refundAmount?: number;
            settledTime?: string;
            settlementNote?: string;
            growthEarned?: number;
            pointsEarned?: number;
            memberLevel?: string;
            memberDiscount?: number;
            couponDiscount?: number;
            couponName?: string;
            /** Format: int64 */
            userCouponId?: number;
            carCover?: string;
            carCategory?: number;
        };
        OrderListResponse: {
            /** @example 0 */
            code: number;
            /** @example ok */
            msg: string;
            data: components["schemas"]["OrderListItem"][];
        };
        OrderRenewPreview: {
            orderNo: string;
            currentEndTime: string;
            /** @description 原样回显请求值 */
            newEndTime: string;
            dayPrice: number;
            extraDays: number;
            rentAmount: number;
            insuranceAmount: number;
            payableAmount: number;
            available: boolean;
            /** @description 不可订时为“续租档期已被预订，请换个还车时间” */
            reason?: string;
        };
        OrderRenewPreviewResponse: {
            /** @example 0 */
            code: number;
            /** @example ok */
            msg: string;
            data: components["schemas"]["OrderRenewPreview"];
        };
        WalletAmountReq: {
            /** @description 金额（元），必须大于 0，最多两位小数 */
            amount?: number;
        };
        WalletBalance: {
            /** @description 可用余额（两位小数） */
            balance: number;
            /** @description 冻结金额（押金，两位小数） */
            frozen: number;
        };
        WalletBalanceResponse: {
            /** @example 0 */
            code: number;
            /** @example ok */
            msg: string;
            data: components["schemas"]["WalletBalance"];
        };
        WalletFlowItem: {
            /** @description 1 充值 2 支付 3 退款 4 冻结 5 解冻 6 扣款/提现 */
            type: number;
            /** @description 正数入账，负数出账 */
            amount: number;
            balanceAfter?: number;
            bizType?: string;
            /** Format: int64 */
            bizId?: number;
            remark?: string;
            /** @example 2026-12-19T22:30:45 */
            createTime: string;
        };
        WalletFlowListResponse: {
            /** @example 0 */
            code: number;
            /** @example ok */
            msg: string;
            data: components["schemas"]["WalletFlowItem"][];
        };
        BenefitLevel: {
            code: string;
            name: string;
            minGrowth: number;
            discountPercent: number;
            pointsMultiplier: number;
            benefits?: string;
        };
        BenefitProfile: {
            /** Format: int64 */
            userId: number;
            levelCode: string;
            levelName: string;
            growth: number;
            points: number;
            discountPercent: number;
            pointsMultiplier: number;
            benefits?: string;
            couponCount: number;
            nextLevel?: components["schemas"]["BenefitLevel"];
            levels: components["schemas"]["BenefitLevel"][];
            growthToNext: number;
            levelProgress: number;
        };
        BenefitProfileResponse: {
            /** @example 0 */
            code: number;
            /** @example ok */
            msg: string;
            data: components["schemas"]["BenefitProfile"];
        };
        BenefitLedgerItem: {
            /** Format: int64 */
            id: number;
            /** @enum {string} */
            kind: "GROWTH" | "POINTS";
            changeValue: number;
            balanceAfter: number;
            bizType: string;
            bizId: string;
            remark?: string;
            createTime: string;
        };
        BenefitLedgerResponse: {
            /** @example 0 */
            code: number;
            /** @example ok */
            msg: string;
            data: components["schemas"]["BenefitLedgerItem"][];
        };
        BenefitCouponTemplate: {
            /** Format: int64 */
            id: number;
            code: string;
            name: string;
            amount: number;
            minSpend: number;
            validDays: number;
            totalStock: number;
            claimedCount: number;
            remainingStock: number;
            perUserLimit: number;
            description?: string;
            claimedByMe: number;
            canClaim: boolean;
        };
        BenefitCouponTemplatesResponse: {
            /** @example 0 */
            code: number;
            /** @example ok */
            msg: string;
            data: components["schemas"]["BenefitCouponTemplate"][];
        };
        BenefitCoupon: {
            /** Format: int64 */
            id: number;
            /** Format: int64 */
            templateId: number;
            code: string;
            name: string;
            amount: number;
            minSpend: number;
            /** @enum {string} */
            status: "UNUSED" | "USED" | "EXPIRED";
            receiveTime: string;
            expireTime: string;
            useTime?: string;
            /** Format: int64 */
            orderId?: number;
            description?: string;
        };
        BenefitCouponListResponse: {
            /** @example 0 */
            code: number;
            /** @example ok */
            msg: string;
            data: components["schemas"]["BenefitCoupon"][];
        };
        BenefitClaimedCoupon: {
            /** Format: int64 */
            id: number;
            /** Format: int64 */
            templateId: number;
            name: string;
            amount: number;
            minSpend: number;
            status: string;
            receiveTime: string;
            expireTime: string;
        };
        BenefitClaimResponse: {
            /** @example 0 */
            code: number;
            /** @example ok */
            msg: string;
            data: components["schemas"]["BenefitClaimedCoupon"];
        };
        OkNoData: {
            /** @example 0 */
            code: number;
            /** @example ok */
            msg: string;
        };
        FeeRuleUpdateReq: {
            /** @description 规则值，不能为负数 */
            value: number;
            /** @description 缺省/null 视为 true */
            enabled?: boolean | null;
            description?: string | null;
        };
        FeeRuleItem: {
            /** Format: int64 */
            id: number;
            ruleType: string;
            ruleCode: string;
            name: string;
            /** @description 为 NULL 时不输出 */
            minValue?: number | null;
            /** @description 为 NULL 时不输出 */
            maxValue?: number | null;
            /** @description 保留两位小数 */
            value: number;
            unit: string;
            sort: number;
            /** @enum {integer} */
            enabled: 0 | 1;
            /** @description 为 NULL 时不输出 */
            description?: string | null;
        };
        FeeRuleUpdated: {
            /** Format: int64 */
            id: number;
            ruleType: string;
            ruleCode: string;
            name: string;
            value: number;
            unit: string;
            /** @enum {integer} */
            enabled: 0 | 1;
            description?: string | null;
        };
        FeeRuleListResponse: {
            /** @example 0 */
            code: number;
            /** @example ok */
            msg: string;
            data: components["schemas"]["FeeRuleItem"][];
        };
        FeeRuleUpdateResponse: {
            /** @example 0 */
            code: number;
            /** @example ok */
            msg: string;
            data: components["schemas"]["FeeRuleUpdated"];
        };
        InspectionPhoto: {
            /** Format: int64 */
            id: number;
            /** @enum {string} */
            category: "BODY" | "INTERIOR" | "DASHBOARD" | "ENERGY" | "DAMAGE" | "OTHER";
            /** @description 落库固定为 photo.jpg / photo.png / photo.webp */
            originName: string;
            contentType: string;
            /** Format: int64 */
            sizeBytes: number;
            sha256: string;
            /** @example 2026-12-26T09:58:00 */
            createTime: string;
        };
        InspectionDetail: {
            /** Format: int64 */
            id: number;
            /** Format: int64 */
            orderId: number;
            /** @enum {string} */
            type: "RETURN";
            /** Format: int64 */
            submitterId: number;
            mileage: number;
            energyLevel: number;
            /** @enum {string} */
            cleanliness: "CLEAN" | "DIRTY";
            damageFlag: boolean;
            /** @description 为 NULL 时不输出 */
            damageDesc?: string | null;
            damageAmount: number;
            photoCount: number;
            /** @enum {string} */
            status: "PENDING" | "APPROVED" | "REJECTED";
            /** Format: int64 */
            reviewerId?: number | null;
            reviewRemark?: string | null;
            reviewTime?: string | null;
            /** @example 2026-12-26T09:58:00 */
            createTime: string;
            orderNo: string;
            orderStatus: number;
            /** Format: int64 */
            userId: number;
            photos: components["schemas"]["InspectionPhoto"][];
            /** @description 仅提交接口返回 */
            abnormal?: boolean;
            /** @description 仅提交接口返回 */
            autoSettled?: boolean;
        };
        InspectionPhotoReq: {
            /** @enum {string} */
            category: "BODY" | "INTERIOR" | "DASHBOARD" | "ENERGY" | "DAMAGE" | "OTHER";
            objectKey: string;
        };
        InspectionSubmitReq: {
            /**
             * @description 目前仅支持 RETURN
             * @default RETURN
             */
            type: string;
            mileage: number;
            energyLevel: number;
            /** @enum {string} */
            cleanliness: "CLEAN" | "DIRTY";
            /** @default false */
            damageFlag: boolean;
            /** @description damageFlag=true 时必填 */
            damageDesc?: string;
            photos: components["schemas"]["InspectionPhotoReq"][];
        };
        InspectionReviewReq: {
            approved: boolean;
            /** @description 驳回时必填 */
            remark?: string;
            /** @description 检查单有车损且通过时必填（0–100000，最多两位小数） */
            damageAmount?: number | null;
        };
        InspectionUploadData: {
            /** @example inspection-staging/3/2f1c9a.jpg */
            objectKey: string;
            category: string;
            originName: string;
            contentType: string;
            /** Format: int64 */
            sizeBytes: number;
            sha256: string;
        };
        InspectionUploadResponse: {
            /** @example 0 */
            code: number;
            /** @example ok */
            msg: string;
            data: components["schemas"]["InspectionUploadData"];
        };
        InspectionDetailResponse: {
            /** @example 0 */
            code: number;
            /** @example ok */
            msg: string;
            data: components["schemas"]["InspectionDetail"];
        };
        InspectionSubmitResponse: {
            /** @example 0 */
            code: number;
            /** @example ok */
            msg: string;
            data: components["schemas"]["InspectionDetail"];
        };
        InspectionListResponse: {
            /** @example 0 */
            code: number;
            /** @example ok */
            msg: string;
            data: components["schemas"]["InspectionDetail"][];
        };
        Contract: {
            /** Format: int64 */
            id?: number;
            contractNo?: string;
            /** Format: int64 */
            orderId?: number;
            /** Format: int64 */
            userId?: number;
            content?: string;
            signName?: string | null;
            signTime?: string | null;
            signIp?: string | null;
            status?: string;
            versionNo?: number;
            fileUrl?: string;
            fileSha256?: string;
            signDigest?: string;
            signCertSn?: string;
            voidReason?: string | null;
            voidTime?: string | null;
            createTime?: string;
        };
        ContractResponse: {
            /** @example 0 */
            code: number;
            /** @example ok */
            msg: string;
            data: components["schemas"]["Contract"];
        };
        ContractListResponse: {
            /** @example 0 */
            code: number;
            /** @example ok */
            msg: string;
            data: components["schemas"]["Contract"][];
        };
        ContractVerifyResponse: {
            /** @example 0 */
            code: number;
            /** @example ok */
            msg: string;
            data: {
                valid?: boolean;
                algorithm?: string;
                fileSha256?: string;
                recordedSha256?: string;
                signDigest?: string;
                signCertSn?: string;
                versionNo?: number;
                status?: string;
            };
        };
        ContractSignReq: {
            signName: string;
        };
        MerchantApplyReq: {
            name?: string;
            licenseNo?: string;
            licenseImg?: string;
            legalPerson?: string;
            contactPhone?: string;
            cityCode?: string;
            address?: string;
            intro?: string;
        };
        MerchantProfileResponse: {
            code?: number;
            msg?: string;
            /** @description 车商资料与网点；未申请时 data 为空/ null */
            data?: Record<string, never>;
        };
        MerchantDashboardResponse: {
            code?: number;
            msg?: string;
            data?: Record<string, never>;
        };
        MerchantCarReq: {
            title?: string;
            /** Format: int64 */
            storeId?: number;
            cityCode?: string;
            category?: number;
            dayPrice?: number;
            deposit?: number;
        };
        MerchantCarPageResponse: {
            code?: number;
            msg?: string;
            /** @description {records, total, page, size} */
            data?: Record<string, never>;
        };
        MerchantOrderPageResponse: {
            code?: number;
            msg?: string;
            /** @description {records, total, page, size} */
            data?: Record<string, never>;
        };
        MerchantAppointmentPageResponse: {
            code?: number;
            msg?: string;
            /** @description {records, total, page, size} */
            data?: Record<string, never>;
        };
        AdminAuditReq: {
            /** @enum {integer} */
            status: 1 | 2;
            remark?: string;
        };
        AdminRefundReq: {
            reason?: string;
        };
        AdminPasswordReq: {
            /** @description 6–32 位，UTF-8 ≤ 72 字节；留空自动生成 10 位随机密码 */
            password?: string;
        };
        AdminConfigReq: {
            key: string;
            value?: string | null;
        };
        AdminStoreReq: {
            /** Format: int64 */
            merchantId?: number;
            name?: string;
            cityCode?: string;
            address?: string;
            lng?: number;
            lat?: number;
            phone?: string;
            openTime?: string;
            closeTime?: string;
            /** @enum {integer} */
            supportReturn?: 0 | 1;
            /** @enum {integer} */
            status?: 0 | 1;
        };
        AdminPageResponse: {
            code?: number;
            msg?: string;
            /** @description {records, total, page, size} */
            data?: Record<string, never>;
        };
        KBCreateDocReq: {
            title?: string;
            category?: string;
            content?: string;
            /** @default v1 */
            version: string;
            /**
             * @default text
             * @enum {string}
             */
            format: "text" | "markdown";
            /** Format: date */
            effectiveFrom?: string;
            /** Format: date */
            effectiveTo?: string;
        };
        KBUpdateDocReq: {
            title?: string;
            category?: string;
            version?: string;
            /** Format: date */
            effectiveFrom?: string;
            /** Format: date */
            effectiveTo?: string;
            /** @description 仅文本类文档可替换正文 */
            content?: string;
        };
        KBCreatedResponse: {
            code?: number;
            msg?: string;
            data?: {
                /** Format: int64 */
                docId?: number;
                /** Format: int64 */
                jobId?: number;
                async?: boolean;
            };
        };
        KBUpdatedResponse: {
            code?: number;
            msg?: string;
            data?: {
                /** Format: int64 */
                docId?: number;
                /** Format: int64 */
                jobId?: number;
            };
        };
        KBUploadResponse: {
            code?: number;
            msg?: string;
            data?: {
                /** Format: int64 */
                docId?: number;
                /** Format: int64 */
                jobId?: number;
                fileName?: string;
                /** @enum {string} */
                fileType?: "PDF" | "DOCX" | "MD" | "TXT";
                async?: boolean;
            };
        };
        KBRebuildAllResponse: {
            code?: number;
            msg?: string;
            data?: {
                /** Format: int64 */
                jobId?: number;
                async?: boolean;
            };
        };
        KBSearchTestReq: {
            question: string;
            /** @default 4 */
            topK: number;
        };
        KBSearchTestResponse: {
            code?: number;
            msg?: string;
            /** @description {question, hits, kept, stages, contextChars} */
            data?: Record<string, never>;
        };
        KBEvaluateReq: {
            /** @default 5 */
            topK: number;
        };
        KBEvaluateResponse: {
            code?: number;
            msg?: string;
            /** @description {cases, hitAtK, mrr, ndcgAtK, failures, elapsedMs} */
            data?: Record<string, never>;
        };
        KBDeleteResponse: {
            code?: number;
            msg?: string;
            data?: {
                deleted?: number;
                vectorDeleted?: boolean;
            };
        };
        KBDocPageResponse: {
            code?: number;
            msg?: string;
            /** @description {records, total, page, size} */
            data?: Record<string, never>;
        };
        KBJobPageResponse: {
            code?: number;
            msg?: string;
            /** @description {records, total, page, size} */
            data?: Record<string, never>;
        };
        KBRetrievalLogPageResponse: {
            code?: number;
            msg?: string;
            /** @description {records, total, page, size} */
            data?: Record<string, never>;
        };
        AIChatStreamReq: {
            message: string;
            sessionId?: string;
            cityCode?: string;
            context?: Record<string, never>;
        };
        InternalKBPutChunksReq: {
            /** Format: int64 */
            revision?: number;
            contentHash?: string;
            embeddingModel?: string;
            chunkerVersion?: string;
            parserVersion?: string;
            chunks?: Record<string, never>[];
        };
        InternalRetrievalLogReq: {
            sessionId?: string;
            requestId?: string;
            question?: string;
            rewrittenQueries?: string[];
            rewrites?: number;
            hits?: Record<string, never>[];
            keptChunkIds?: number[];
            webFallback?: boolean;
            webSources?: Record<string, never>[];
            grounded?: boolean | null;
            timings?: Record<string, never>;
            promptTokens?: number;
            completionTokens?: number;
            latencyMs?: number;
        };
        InternalSessionTurnReq: {
            sessionId: string;
            requestId: string;
            content: string;
            tokens?: number;
            elapsedMs?: number;
            summary?: string;
            summaryMessageId?: number;
        };
        InternalToolLogReq: {
            sessionId?: string;
            toolName: string;
            args?: string;
            success?: boolean;
            costMs?: number;
            errorMsg?: string;
        };
    };
    responses: {
        /** @description 参数错误（code=4001） */
        BadRequest: {
            headers: {
                [name: string]: unknown;
            };
            content: {
                "application/json": components["schemas"]["ErrorBody"];
            };
        };
        /** @description 登录限流（code=429） */
        TooManyRequests: {
            headers: {
                [name: string]: unknown;
            };
            content: {
                "application/json": components["schemas"]["ErrorBody"];
            };
        };
        /** @description 未登录或登录已过期（code=401，过滤器链形态带 data:null） */
        Unauthorized: {
            headers: {
                [name: string]: unknown;
            };
            content: {
                "application/json": components["schemas"]["ErrorBodyWithNullData"];
            };
        };
        /** @description 已登录但角色无权访问（code=403，带 data:null） */
        Forbidden: {
            headers: {
                [name: string]: unknown;
            };
            content: {
                "application/json": components["schemas"]["ErrorBodyWithNullData"];
            };
        };
    };
    parameters: never;
    requestBodies: never;
    headers: never;
    pathItems: never;
}
export type $defs = Record<string, never>;
export type operations = Record<string, never>;
