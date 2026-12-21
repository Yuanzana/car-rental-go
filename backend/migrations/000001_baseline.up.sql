-- ============================================================
-- AI 智能汽车租赁系统 · 数据库脚本 (MySQL 8.0)
-- 字符集 utf8mb4 / 引擎 InnoDB
-- 说明：本脚本为「汽车租赁」领域模型，非房源/租房模型
-- ============================================================

CREATE DATABASE IF NOT EXISTS car_rental
  DEFAULT CHARACTER SET utf8mb4 COLLATE utf8mb4_general_ci;
USE car_rental;

SET NAMES utf8mb4;
SET FOREIGN_KEY_CHECKS = 0;

-- ============================================================
-- 一、系统与权限
-- ============================================================

DROP TABLE IF EXISTS sys_user;
CREATE TABLE sys_user (
  id            BIGINT       NOT NULL AUTO_INCREMENT,
  username      VARCHAR(50)  NOT NULL COMMENT '登录名',
  password      VARCHAR(100) NOT NULL COMMENT 'BCrypt 密文',
  nickname      VARCHAR(50)  DEFAULT NULL,
  phone         VARCHAR(20)  DEFAULT NULL,
  email         VARCHAR(100) DEFAULT NULL,
  avatar        VARCHAR(255) DEFAULT NULL,
  gender        TINYINT      DEFAULT 0 COMMENT '0未知 1男 2女',
  real_name     VARCHAR(50)  DEFAULT NULL COMMENT '实名',
  id_card       VARCHAR(32)  DEFAULT NULL COMMENT '身份证（脱敏存储）',
  driver_license VARCHAR(32) DEFAULT NULL COMMENT '驾照号',
  auth_status   TINYINT      DEFAULT 0 COMMENT '实名认证 0未提交 1待审 2通过 3驳回',
  auth_remark   VARCHAR(255) DEFAULT NULL,
  role          VARCHAR(20)  NOT NULL DEFAULT 'CUSTOMER' COMMENT 'CUSTOMER/MERCHANT/ADMIN',
  status        TINYINT      DEFAULT 1 COMMENT '1正常 0禁用',
  token_version INT          NOT NULL DEFAULT 0 COMMENT '令牌版本，禁用/改密时自增使旧 JWT 失效',
  demo_managed_hash VARCHAR(64) DEFAULT NULL COMMENT '演示流程管理的 BCrypt 密文 SHA-256 指纹；管理员改密后为 !USER_OWNED! 或不再匹配',
  last_login    DATETIME     DEFAULT NULL,
  create_time   DATETIME     DEFAULT CURRENT_TIMESTAMP,
  update_time   DATETIME     DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  deleted       TINYINT      DEFAULT 0,
  PRIMARY KEY (id),
  UNIQUE KEY uk_username (username),
  KEY idx_phone (phone),
  KEY idx_role (role)
) ENGINE=InnoDB COMMENT='用户（三端共用）';

DROP TABLE IF EXISTS sys_config;
CREATE TABLE sys_config (
  id           BIGINT      NOT NULL AUTO_INCREMENT,
  config_key   VARCHAR(64) NOT NULL,
  config_value TEXT        DEFAULT NULL,
  encrypted    TINYINT     DEFAULT 0 COMMENT '1表示值加密存储（如 API Key）',
  remark       VARCHAR(255) DEFAULT NULL,
  update_time  DATETIME    DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  UNIQUE KEY uk_key (config_key)
) ENGINE=InnoDB COMMENT='系统配置 / AI 参数';

DROP TABLE IF EXISTS sys_file;
CREATE TABLE sys_file (
  id          BIGINT       NOT NULL AUTO_INCREMENT,
  biz_type    VARCHAR(32)  DEFAULT NULL COMMENT 'car/avatar/report/kb',
  origin_name VARCHAR(255) DEFAULT NULL,
  url         VARCHAR(500) NOT NULL,
  size        BIGINT       DEFAULT 0,
  uploader_id BIGINT       DEFAULT NULL,
  create_time DATETIME     DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  KEY idx_biz (biz_type)
) ENGINE=InnoDB COMMENT='文件表';

-- ============================================================
-- 二、车商与门店
-- ============================================================

DROP TABLE IF EXISTS merchant;
CREATE TABLE merchant (
  id           BIGINT       NOT NULL AUTO_INCREMENT,
  user_id      BIGINT       NOT NULL COMMENT '法人账号 sys_user.id',
  name         VARCHAR(100) NOT NULL COMMENT '公司/门店名',
  license_no   VARCHAR(64)  DEFAULT NULL COMMENT '营业执照号',
  license_img  VARCHAR(255) DEFAULT NULL,
  legal_person VARCHAR(50)  DEFAULT NULL,
  contact_phone VARCHAR(20) DEFAULT NULL,
  city_code    VARCHAR(20)  DEFAULT NULL,
  address      VARCHAR(255) DEFAULT NULL,
  intro        TEXT         DEFAULT NULL,
  audit_status TINYINT      DEFAULT 0 COMMENT '0待审 1通过 2驳回',
  audit_remark VARCHAR(255) DEFAULT NULL,
  score        DECIMAL(2,1) DEFAULT 5.0 COMMENT '综合评分',
  status       TINYINT      DEFAULT 1,
  create_time  DATETIME     DEFAULT CURRENT_TIMESTAMP,
  update_time  DATETIME     DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  deleted      TINYINT      DEFAULT 0,
  PRIMARY KEY (id),
  KEY idx_user (user_id),
  KEY idx_audit (audit_status)
) ENGINE=InnoDB COMMENT='车商（原租房项目的房东，业务语义已重构）';

DROP TABLE IF EXISTS store;
CREATE TABLE store (
  id            BIGINT       NOT NULL AUTO_INCREMENT,
  merchant_id   BIGINT       NOT NULL,
  name          VARCHAR(100) NOT NULL COMMENT '网点名（如 虹桥机场店）',
  city_code     VARCHAR(20)  NOT NULL,
  address       VARCHAR(255) DEFAULT NULL,
  lng           DECIMAL(10,6) DEFAULT NULL COMMENT 'GCJ-02 经度',
  lat           DECIMAL(10,6) DEFAULT NULL COMMENT 'GCJ-02 纬度',
  phone         VARCHAR(20)  DEFAULT NULL,
  open_time     VARCHAR(10)  DEFAULT '08:00',
  close_time    VARCHAR(10)  DEFAULT '20:00',
  support_return TINYINT     DEFAULT 1 COMMENT '是否支持异地还车',
  status        TINYINT      DEFAULT 1,
  create_time   DATETIME     DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  KEY idx_merchant (merchant_id),
  KEY idx_city (city_code)
) ENGINE=InnoDB COMMENT='取还车网点';

-- ============================================================
-- 三、车辆主数据
-- ============================================================

DROP TABLE IF EXISTS car_brand;
CREATE TABLE car_brand (
  id         BIGINT      NOT NULL AUTO_INCREMENT,
  name       VARCHAR(50) NOT NULL,
  logo       VARCHAR(255) DEFAULT NULL,
  initial    CHAR(1)     DEFAULT NULL COMMENT '首字母，用于索引栏',
  sort       INT         DEFAULT 0,
  PRIMARY KEY (id),
  UNIQUE KEY uk_name (name)
) ENGINE=InnoDB COMMENT='品牌';

DROP TABLE IF EXISTS car_series;
CREATE TABLE car_series (
  id       BIGINT      NOT NULL AUTO_INCREMENT,
  brand_id BIGINT      NOT NULL,
  name     VARCHAR(80) NOT NULL,
  PRIMARY KEY (id),
  KEY idx_brand (brand_id)
) ENGINE=InnoDB COMMENT='车系';

DROP TABLE IF EXISTS car;
CREATE TABLE car (
  id            BIGINT       NOT NULL AUTO_INCREMENT,
  merchant_id   BIGINT       NOT NULL,
  store_id      BIGINT       NOT NULL COMMENT '默认取车网点',
  city_code     VARCHAR(20)  NOT NULL COMMENT '冗余，便于筛选',
  title         VARCHAR(120) NOT NULL COMMENT '如 宝马3系 2023款 325Li',
  brand_id      BIGINT       DEFAULT NULL,
  series_id     BIGINT       DEFAULT NULL,
  category      TINYINT      DEFAULT 1 COMMENT '1经济 2舒适 3豪华 4SUV 5MPV 6新能源',
  plate_no      VARCHAR(20)  NOT NULL COMMENT '车牌（唯一索引 uk_plate；展示时脱敏）',
  seat_num      TINYINT      DEFAULT 5,
  gearbox       TINYINT      DEFAULT 1 COMMENT '1自动 2手动',
  energy        TINYINT      DEFAULT 1 COMMENT '1汽油 2纯电 3混动',
  displacement  VARCHAR(20)  DEFAULT NULL COMMENT '排量/续航',
  day_price     DECIMAL(10,2) NOT NULL COMMENT '日租金',
  deposit       DECIMAL(10,2) NOT NULL DEFAULT 0 COMMENT '押金',
  mileage       INT          DEFAULT 0 COMMENT '表显里程 km',
  register_date DATE         DEFAULT NULL COMMENT '上牌日期',
  insurance_expire DATE      DEFAULT NULL,
  inspect_expire   DATE      DEFAULT NULL,
  cover_img     VARCHAR(255) DEFAULT NULL,
  description   TEXT         DEFAULT NULL COMMENT '可由 AI 文案助手生成',
  tags          VARCHAR(255) DEFAULT NULL COMMENT '免费取消,不限里程,含基础保险',
  score         DECIMAL(2,1) DEFAULT 5.0,
  rent_count    INT          DEFAULT 0 COMMENT '累计出租次数',
  status        TINYINT      DEFAULT 0 COMMENT '0下架 1上架 2维护中',
  audit_status  TINYINT      DEFAULT 0 COMMENT '0待审 1通过 2驳回',
  audit_remark  VARCHAR(255) DEFAULT NULL,
  create_time   DATETIME     DEFAULT CURRENT_TIMESTAMP,
  update_time   DATETIME     DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  deleted       TINYINT      DEFAULT 0,
  PRIMARY KEY (id),
  UNIQUE KEY uk_plate (plate_no),
  KEY idx_merchant (merchant_id),
  KEY idx_city_status (city_code, status),
  KEY idx_category (category),
  KEY idx_price (day_price),
  KEY idx_brand (brand_id)
) ENGINE=InnoDB COMMENT='车辆';

DROP TABLE IF EXISTS car_image;
CREATE TABLE car_image (
  id       BIGINT       NOT NULL AUTO_INCREMENT,
  car_id   BIGINT       NOT NULL,
  url      VARCHAR(255) NOT NULL,
  sort     INT          DEFAULT 0,
  PRIMARY KEY (id),
  KEY idx_car (car_id)
) ENGINE=InnoDB COMMENT='车辆图集';

-- 核心：按天占位，防超卖
DROP TABLE IF EXISTS car_calendar;
CREATE TABLE car_calendar (
  id         BIGINT       NOT NULL AUTO_INCREMENT,
  car_id     BIGINT       NOT NULL,
  biz_date   DATE         NOT NULL,
  status     TINYINT      NOT NULL DEFAULT 0 COMMENT '0可租 1已租 2锁定(待支付) 3维护',
  order_id   BIGINT       DEFAULT NULL,
  price      DECIMAL(10,2) DEFAULT NULL COMMENT '当日价，空则取 car.day_price',
  PRIMARY KEY (id),
  UNIQUE KEY uk_car_date (car_id, biz_date),
  KEY idx_order (order_id)
) ENGINE=InnoDB COMMENT='车辆可用日历（唯一索引防并发占位）';

-- ============================================================
-- 四、交易
-- ============================================================

DROP TABLE IF EXISTS rental_order;
CREATE TABLE rental_order (
  id             BIGINT       NOT NULL AUTO_INCREMENT,
  order_no       VARCHAR(32)  NOT NULL,
  user_id        BIGINT       NOT NULL,
  merchant_id    BIGINT       NOT NULL,
  car_id         BIGINT       NOT NULL,
  car_title      VARCHAR(120) DEFAULT NULL COMMENT '快照，防车辆改名后历史订单失真',
  store_id       BIGINT       NOT NULL COMMENT '取车网点',
  return_store_id BIGINT      DEFAULT NULL COMMENT '还车网点，异地时不同',
  start_time     DATETIME     NOT NULL,
  end_time       DATETIME     NOT NULL,
  rent_days      INT          NOT NULL,
  day_price      DECIMAL(10,2) NOT NULL,
  rent_amount    DECIMAL(10,2) NOT NULL COMMENT '租金',
  insurance_amount DECIMAL(10,2) DEFAULT 0,
  one_way_fee    DECIMAL(10,2) DEFAULT 0 COMMENT '异地还车费',
  discount_amount DECIMAL(10,2) DEFAULT 0,
  user_coupon_id BIGINT       DEFAULT NULL,
  member_level   VARCHAR(24)  DEFAULT NULL,
  member_discount DECIMAL(12,2) NOT NULL DEFAULT 0,
  coupon_discount DECIMAL(12,2) NOT NULL DEFAULT 0,
  coupon_name    VARCHAR(64)  DEFAULT NULL,
  deposit_amount DECIMAL(10,2) DEFAULT 0 COMMENT '押金（冻结，不参与营收）',
  total_amount   DECIMAL(10,2) NOT NULL COMMENT '应付 = 租金+保险+异地费-优惠',
  paid_amount    DECIMAL(12,2) NOT NULL DEFAULT 0 COMMENT '实际已付（改期/续租后可能高于原 total_amount）',
  change_fee     DECIMAL(12,2) NOT NULL DEFAULT 0,
  cancel_fee     DECIMAL(12,2) NOT NULL DEFAULT 0,
  late_fee       DECIMAL(12,2) NOT NULL DEFAULT 0,
  cleaning_fee   DECIMAL(12,2) NOT NULL DEFAULT 0,
  energy_fee     DECIMAL(12,2) NOT NULL DEFAULT 0,
  early_refund   DECIMAL(12,2) NOT NULL DEFAULT 0,
  extra_fee      DECIMAL(12,2) NOT NULL DEFAULT 0,
  deposit_deducted DECIMAL(12,2) NOT NULL DEFAULT 0,
  settled_amount DECIMAL(12,2) DEFAULT NULL,
  refund_amount  DECIMAL(12,2) NOT NULL DEFAULT 0,
  settled_time   DATETIME     DEFAULT NULL,
  settlement_note VARCHAR(500) DEFAULT NULL,
  growth_earned  INT          NOT NULL DEFAULT 0,
  points_earned  INT          NOT NULL DEFAULT 0,
  status         TINYINT      NOT NULL DEFAULT 10
        COMMENT '10待支付 20待取车 30租用中 40待还车 50已完成 60已取消 70退款中 80已退款 90异常',
  pay_time       DATETIME     DEFAULT NULL,
  pay_type       TINYINT      DEFAULT NULL COMMENT '1钱包 2模拟在线支付',
  pay_no         VARCHAR(64)  DEFAULT NULL,
  pickup_time    DATETIME     DEFAULT NULL COMMENT '实际取车',
  pickup_mileage INT          DEFAULT NULL,
  pickup_energy  INT          NOT NULL DEFAULT 100,
  return_time    DATETIME     DEFAULT NULL COMMENT '实际还车',
  return_mileage INT          DEFAULT NULL,
  cancel_reason  VARCHAR(255) DEFAULT NULL,
  remark         TEXT NULL COMMENT '订单备注/还车检查及审核备注（业务层限制 500 字，存储留足余量）',
  create_time    DATETIME     DEFAULT CURRENT_TIMESTAMP,
  update_time    DATETIME     DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  UNIQUE KEY uk_order_no (order_no),
  KEY idx_user_status (user_id, status),
  KEY idx_merchant (merchant_id),
  KEY idx_car (car_id),
  KEY idx_create (create_time)
) ENGINE=InnoDB COMMENT='租赁订单';

DROP TABLE IF EXISTS order_status_log;
CREATE TABLE order_status_log (
  id          BIGINT      NOT NULL AUTO_INCREMENT,
  order_id    BIGINT      NOT NULL,
  from_status TINYINT     DEFAULT NULL,
  to_status   TINYINT     NOT NULL,
  operator_id BIGINT      DEFAULT NULL,
  operator_type VARCHAR(16) DEFAULT 'USER' COMMENT 'USER/MERCHANT/ADMIN/SYSTEM',
  reason      TEXT         DEFAULT NULL,
  create_time DATETIME    DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  KEY idx_order (order_id, create_time)
) ENGINE=InnoDB COMMENT='订单状态流水（前端时间线数据源）';

DROP TABLE IF EXISTS order_idempotency;
CREATE TABLE order_idempotency (
  id           BIGINT       NOT NULL AUTO_INCREMENT,
  order_id     BIGINT       NOT NULL COMMENT 'rental_order.id',
  op_type      VARCHAR(32)  NOT NULL COMMENT '操作类型，如 CHANGE_TIME',
  request_id   VARCHAR(64)  NOT NULL COMMENT '客户端 Idempotency-Key（8-64 位 [A-Za-z0-9_-]）',
  request_hash CHAR(64)     NOT NULL COMMENT '规范化请求参数的 SHA-256（十六进制）',
  create_time  DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  UNIQUE KEY uk_order_idempotency (order_id, op_type, request_id),
  KEY idx_order_idempotency_order (order_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='订单写操作幂等记录（成功请求随事务写入，失败回滚）';

DROP TABLE IF EXISTS order_create_idempotency;
CREATE TABLE order_create_idempotency (
  id           BIGINT       NOT NULL AUTO_INCREMENT,
  user_id      BIGINT       NOT NULL COMMENT 'sys_user.id',
  request_id   VARCHAR(64)  NOT NULL COMMENT '客户端 Idempotency-Key（8-64 位 [A-Za-z0-9_-]）',
  request_hash CHAR(64)     NOT NULL COMMENT '规范化下单参数的 SHA-256（十六进制）',
  order_id     BIGINT       NOT NULL COMMENT 'rental_order.id',
  order_no     VARCHAR(40)  NOT NULL COMMENT 'rental_order.order_no',
  create_time  DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  UNIQUE KEY uk_order_create_idempotency (user_id, request_id),
  KEY idx_order_create_order (order_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='下单幂等记录（按用户隔离 key，成功请求随事务写入）';

DROP TABLE IF EXISTS order_money_op;
CREATE TABLE order_money_op (
  id          BIGINT       NOT NULL AUTO_INCREMENT,
  order_id    BIGINT       NOT NULL,
  op          VARCHAR(64)  NOT NULL COMMENT 'PAY/DEPOSIT_FREEZE/CANCEL_REFUND/CANCEL_UNFREEZE/ADMIN_REFUND/ADMIN_UNFREEZE/RETURN_UNFREEZE/RETURN_DEPOSIT_SETTLE/...',
  amount      DECIMAL(12,2) NOT NULL DEFAULT 0,
  create_time DATETIME     DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  UNIQUE KEY uk_order_op (order_id, op)
) ENGINE=InnoDB COMMENT='订单资金操作幂等键（重复支付/退款防护）';

DROP TABLE IF EXISTS insurance_package;
CREATE TABLE insurance_package (
  id       BIGINT       NOT NULL AUTO_INCREMENT,
  name     VARCHAR(50)  NOT NULL COMMENT '基础保障/全面保障',
  price    DECIMAL(10,2) NOT NULL COMMENT '每日价格',
  coverage VARCHAR(500) DEFAULT NULL COMMENT '保障范围说明',
  sort     INT          DEFAULT 0,
  status   TINYINT      DEFAULT 1,
  PRIMARY KEY (id)
) ENGINE=InnoDB COMMENT='保险套餐';

DROP TABLE IF EXISTS contract;
CREATE TABLE contract (
  id           BIGINT      NOT NULL AUTO_INCREMENT,
  contract_no  VARCHAR(32) NOT NULL,
  order_id     BIGINT      NOT NULL,
  user_id      BIGINT      NOT NULL,
  content      MEDIUMTEXT  DEFAULT NULL COMMENT '渲染后的合同正文',
  sign_name    VARCHAR(50) DEFAULT NULL COMMENT '签署人姓名',
  sign_time    DATETIME    DEFAULT NULL,
  sign_ip      VARCHAR(64) DEFAULT NULL,
  file_url     VARCHAR(255) DEFAULT NULL COMMENT 'PDF 地址',
  status       TINYINT     DEFAULT 0 COMMENT '0待签 1已签 2作废',
  version_no   INT          NOT NULL DEFAULT 1,
  file_sha256  CHAR(64)     DEFAULT NULL,
  sign_digest  CHAR(64)     DEFAULT NULL,
  sign_cert_sn VARCHAR(64)  DEFAULT NULL,
  void_reason  VARCHAR(255) DEFAULT NULL,
  void_time    DATETIME     DEFAULT NULL,
  create_time  DATETIME    DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  UNIQUE KEY uk_contract_no (contract_no),
  KEY idx_order (order_id)
) ENGINE=InnoDB COMMENT='电子合同';

DROP TABLE IF EXISTS wallet;
CREATE TABLE wallet (
  id            BIGINT      NOT NULL AUTO_INCREMENT,
  user_id       BIGINT      NOT NULL,
  balance       DECIMAL(12,2) DEFAULT 0 COMMENT '可用余额',
  frozen        DECIMAL(12,2) DEFAULT 0 COMMENT '冻结（押金）',
  update_time   DATETIME    DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  UNIQUE KEY uk_user (user_id)
) ENGINE=InnoDB COMMENT='钱包';

DROP TABLE IF EXISTS wallet_flow;
CREATE TABLE wallet_flow (
  id          BIGINT       NOT NULL AUTO_INCREMENT,
  user_id     BIGINT       NOT NULL,
  type        TINYINT      NOT NULL COMMENT '1充值 2支付 3退款 4冻结 5解冻 6扣款(违约金)',
  amount      DECIMAL(12,2) NOT NULL COMMENT '正数入账，负数出账',
  balance_after DECIMAL(12,2) DEFAULT NULL,
  biz_type    VARCHAR(32)  DEFAULT NULL COMMENT 'ORDER/DEPOSIT/RECHARGE',
  biz_id      BIGINT       DEFAULT NULL,
  remark      VARCHAR(255) DEFAULT NULL,
  idempotency_key VARCHAR(64) DEFAULT NULL COMMENT '充值/提现请求幂等键（Idempotency-Key），其他业务流水为 NULL',
  create_time DATETIME     DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  KEY idx_user_time (user_id, create_time),
  UNIQUE KEY uk_wallet_flow_user_key (user_id, idempotency_key)
) ENGINE=InnoDB COMMENT='钱包流水';

DROP TABLE IF EXISTS payment;
CREATE TABLE payment (
  id          BIGINT       NOT NULL AUTO_INCREMENT,
  pay_no      VARCHAR(64)  NOT NULL,
  order_id    BIGINT       NOT NULL,
  user_id     BIGINT       NOT NULL,
  amount      DECIMAL(10,2) NOT NULL,
  channel     TINYINT      DEFAULT 1 COMMENT '1钱包 2模拟在线',
  status      TINYINT      DEFAULT 0 COMMENT '0待支付 1成功 2失败 3已退',
  paid_time   DATETIME     DEFAULT NULL,
  create_time DATETIME     DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  UNIQUE KEY uk_pay_no (pay_no),
  KEY idx_order (order_id)
) ENGINE=InnoDB COMMENT='支付单';

DROP TABLE IF EXISTS refund;
CREATE TABLE refund (
  id          BIGINT       NOT NULL AUTO_INCREMENT,
  refund_no   VARCHAR(64)  NOT NULL,
  order_id    BIGINT       NOT NULL,
  payment_id  BIGINT       DEFAULT NULL,
  amount      DECIMAL(10,2) NOT NULL,
  reason      VARCHAR(255) DEFAULT NULL,
  status      TINYINT      DEFAULT 0 COMMENT '0处理中 1成功 2失败',
  create_time DATETIME     DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  UNIQUE KEY uk_refund_no (refund_no),
  KEY idx_order (order_id)
) ENGINE=InnoDB COMMENT='退款单';

-- ============================================================
-- 五、互动与运营
-- ============================================================

DROP TABLE IF EXISTS appointment;
CREATE TABLE appointment (
  id         BIGINT      NOT NULL AUTO_INCREMENT,
  user_id    BIGINT      NOT NULL,
  car_id     BIGINT      NOT NULL,
  store_id   BIGINT      DEFAULT NULL,
  appoint_time DATETIME   NOT NULL,
  type       TINYINT      DEFAULT 1 COMMENT '1到店看车 2上门试驾',
  status     TINYINT      DEFAULT 0 COMMENT '0待确认 1已确认 2已完成 3已取消',
  remark     VARCHAR(255) DEFAULT NULL,
  create_time DATETIME    DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  KEY idx_user (user_id),
  KEY idx_car_time (car_id, appoint_time)
) ENGINE=InnoDB COMMENT='预约看车/试驾';

DROP TABLE IF EXISTS favorite;
CREATE TABLE favorite (
  id          BIGINT   NOT NULL AUTO_INCREMENT,
  user_id     BIGINT   NOT NULL,
  car_id      BIGINT   NOT NULL,
  create_time DATETIME DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  UNIQUE KEY uk_user_car (user_id, car_id)
) ENGINE=InnoDB COMMENT='收藏';

DROP TABLE IF EXISTS car_review;
CREATE TABLE car_review (
  id          BIGINT   NOT NULL AUTO_INCREMENT,
  order_id    BIGINT   NOT NULL,
  car_id      BIGINT   NOT NULL,
  user_id     BIGINT   NOT NULL,
  score       TINYINT  NOT NULL COMMENT '1-5',
  content     VARCHAR(1000) DEFAULT NULL,
  images      VARCHAR(1000) DEFAULT NULL COMMENT '逗号分隔',
  reply       VARCHAR(500)  DEFAULT NULL COMMENT '商家回复',
  status      TINYINT  DEFAULT 1 COMMENT '1显示 0隐藏',
  create_time DATETIME DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  UNIQUE KEY uk_order (order_id),
  KEY idx_car (car_id)
) ENGINE=InnoDB COMMENT='评价';

DROP TABLE IF EXISTS report;
CREATE TABLE report (
  id          BIGINT      NOT NULL AUTO_INCREMENT,
  order_id    BIGINT      DEFAULT NULL,
  car_id      BIGINT      DEFAULT NULL,
  user_id     BIGINT      NOT NULL,
  merchant_id BIGINT      DEFAULT NULL,
  type        TINYINT     DEFAULT 1 COMMENT '1故障 2事故 3违章 4其他',
  content     VARCHAR(1000) DEFAULT NULL,
  images      VARCHAR(1000) DEFAULT NULL,
  handle_status TINYINT   DEFAULT 0 COMMENT '0待处理 1处理中 2已解决',
  handle_remark VARCHAR(500) DEFAULT NULL,
  create_time DATETIME    DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  KEY idx_merchant (merchant_id),
  KEY idx_user (user_id)
) ENGINE=InnoDB COMMENT='报修/事故上报';

DROP TABLE IF EXISTS message;
CREATE TABLE message (
  id          BIGINT      NOT NULL AUTO_INCREMENT,
  user_id     BIGINT      NOT NULL,
  type        TINYINT     DEFAULT 1 COMMENT '1系统 2订单 3预约 4报修 5AI',
  title       VARCHAR(100) DEFAULT NULL,
  content     VARCHAR(1000) DEFAULT NULL,
  biz_id      BIGINT      DEFAULT NULL,
  is_read     TINYINT     DEFAULT 0,
  create_time DATETIME    DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  KEY idx_user_read (user_id, is_read)
) ENGINE=InnoDB COMMENT='站内消息';

DROP TABLE IF EXISTS banner;
CREATE TABLE banner (
  id       BIGINT      NOT NULL AUTO_INCREMENT,
  title    VARCHAR(100) DEFAULT NULL,
  image    VARCHAR(255) NOT NULL,
  link     VARCHAR(255) DEFAULT NULL,
  position TINYINT     DEFAULT 1 COMMENT '1首页轮播 2登录页',
  sort     INT         DEFAULT 0,
  status   TINYINT     DEFAULT 1,
  PRIMARY KEY (id)
) ENGINE=InnoDB COMMENT='轮播';

DROP TABLE IF EXISTS community_post;
CREATE TABLE community_post (
  id          BIGINT      NOT NULL AUTO_INCREMENT,
  user_id     BIGINT      NOT NULL,
  title       VARCHAR(120) DEFAULT NULL,
  content     TEXT        DEFAULT NULL,
  images      VARCHAR(1000) DEFAULT NULL,
  topic       VARCHAR(50) DEFAULT NULL COMMENT '如 自驾游/用车心得',
  like_count  INT         DEFAULT 0,
  comment_count INT       DEFAULT 0,
  status      TINYINT     DEFAULT 1 COMMENT '1正常 0下架 2待审',
  create_time DATETIME    DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  KEY idx_topic (topic),
  KEY idx_status_time (status, create_time)
) ENGINE=InnoDB COMMENT='社区帖子';

DROP TABLE IF EXISTS community_comment;
CREATE TABLE community_comment (
  id          BIGINT      NOT NULL AUTO_INCREMENT,
  post_id     BIGINT      NOT NULL,
  user_id     BIGINT      NOT NULL,
  parent_id   BIGINT      DEFAULT NULL,
  content     VARCHAR(1000) DEFAULT NULL,
  status      TINYINT     DEFAULT 1,
  create_time DATETIME    DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  KEY idx_post (post_id)
) ENGINE=InnoDB COMMENT='社区评论';

DROP TABLE IF EXISTS sensitive_word;
CREATE TABLE sensitive_word (
  id      BIGINT      NOT NULL AUTO_INCREMENT,
  word    VARCHAR(64) NOT NULL,
  PRIMARY KEY (id),
  UNIQUE KEY uk_word (word)
) ENGINE=InnoDB COMMENT='敏感词';

-- ============================================================
-- 六、AI 模块
-- ============================================================

DROP TABLE IF EXISTS ai_kb_doc;
CREATE TABLE ai_kb_doc (
  id          BIGINT      NOT NULL AUTO_INCREMENT,
  title       VARCHAR(150) NOT NULL,
  category    VARCHAR(50) DEFAULT NULL COMMENT '流程/押金/保险/违章',
  file_url    VARCHAR(255) DEFAULT NULL COMMENT '源文件在存储里的键',
  file_type   VARCHAR(16) DEFAULT NULL COMMENT 'PDF/DOCX/MD/TXT/TEXT；粘贴的文本类文档为 TEXT',
  file_name   VARCHAR(255) DEFAULT NULL COMMENT '原始文件名',
  format      VARCHAR(16) DEFAULT 'text' COMMENT '文本类正文格式 text/markdown',
  content     LONGTEXT    DEFAULT NULL COMMENT '文本类正文/文件类解析后的全文',
  chunk_count INT         DEFAULT 0,
  version     VARCHAR(20) DEFAULT 'v1',
  status      TINYINT     DEFAULT 0 COMMENT '0待处理 1已入库 2失败',
  stage       VARCHAR(16) NOT NULL DEFAULT 'UPLOADED' COMMENT 'UPLOADED/PARSING/CHUNKING/EMBEDDING/INDEXED/FAILED',
  progress    TINYINT     NOT NULL DEFAULT 0 COMMENT '0-100',
  embed_error VARCHAR(500) DEFAULT NULL COMMENT '向量化失败原因',
  revision    BIGINT      NOT NULL DEFAULT 0 COMMENT '内容版本，用于丢弃过期的异步向量化任务',
  effective_from DATE     DEFAULT NULL COMMENT '规则生效日；检索时过滤',
  effective_to   DATE     DEFAULT NULL COMMENT '规则失效日（不含）',
  content_hash CHAR(64)   DEFAULT NULL COMMENT '解析后正文的 SHA-256',
  embedding_model VARCHAR(64) DEFAULT NULL COMMENT '入库时使用的向量模型',
  chunker_version VARCHAR(32) DEFAULT NULL COMMENT '切分器版本',
  parser_version  VARCHAR(32) DEFAULT NULL COMMENT '解析器版本',
  uploader_id BIGINT      DEFAULT NULL,
  last_job_id BIGINT      DEFAULT NULL,
  create_time DATETIME    DEFAULT CURRENT_TIMESTAMP,
  update_time DATETIME    DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  KEY idx_category (category),
  KEY idx_kb_doc_stage (stage)
) ENGINE=InnoDB COMMENT='知识库文档';

DROP TABLE IF EXISTS ai_kb_chunk;
CREATE TABLE ai_kb_chunk (
  id          BIGINT      NOT NULL AUTO_INCREMENT,
  doc_id      BIGINT      NOT NULL,
  chunk_index INT         NOT NULL,
  level       VARCHAR(8)  NOT NULL DEFAULT 'CHILD' COMMENT 'PARENT 父块 / CHILD 子块',
  parent_id   BIGINT      DEFAULT NULL COMMENT '子块所属父块的 id',
  section_path VARCHAR(512) DEFAULT NULL COMMENT '章节路径',
  page_no     INT         DEFAULT NULL COMMENT 'PDF 页码',
  content     TEXT        NOT NULL,
  token_count INT         DEFAULT 0,
  content_hash CHAR(64)   DEFAULT NULL,
  embedding   MEDIUMTEXT  DEFAULT NULL COMMENT 'JSON 数组，备用；正式检索走向量库',
  create_time DATETIME    DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  KEY idx_doc (doc_id, chunk_index),
  KEY idx_chunk_parent (parent_id),
  KEY idx_chunk_doc_level (doc_id, level)
) ENGINE=InnoDB COMMENT='知识库分块（可在启动时重建向量）';

DROP TABLE IF EXISTS ai_chat_session;
CREATE TABLE ai_chat_session (
  id          BIGINT      NOT NULL AUTO_INCREMENT,
  session_id  VARCHAR(64) NOT NULL,
  user_id     BIGINT      DEFAULT NULL COMMENT '游客可为空',
  title       VARCHAR(100) DEFAULT NULL COMMENT '首句摘要',
  message_count INT       DEFAULT 0,
  summary     TEXT         DEFAULT NULL COMMENT '滚动对话摘要',
  summary_message_id BIGINT DEFAULT 0 COMMENT '摘要已覆盖到的消息 id',
  create_time DATETIME    DEFAULT CURRENT_TIMESTAMP,
  update_time DATETIME    DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  UNIQUE KEY uk_session (session_id),
  KEY idx_user (user_id)
) ENGINE=InnoDB COMMENT='AI 会话';

DROP TABLE IF EXISTS ai_chat_message;
CREATE TABLE ai_chat_message (
  id          BIGINT      NOT NULL AUTO_INCREMENT,
  session_id  VARCHAR(64) NOT NULL,
  request_id  VARCHAR(64) DEFAULT NULL COMMENT '一次对话请求的幂等标识',
  role        VARCHAR(16) NOT NULL COMMENT 'user/assistant/tool',
  content     MEDIUMTEXT  DEFAULT NULL,
  tool_name   VARCHAR(64) DEFAULT NULL,
  tokens      INT         DEFAULT 0,
  elapsed_ms  INT         DEFAULT 0,
  create_time DATETIME    DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  UNIQUE KEY uk_message_request (session_id, role, request_id),
  KEY idx_session (session_id, id)
) ENGINE=InnoDB COMMENT='AI 消息';

DROP TABLE IF EXISTS ai_session_cleanup;
CREATE TABLE ai_session_cleanup (
  session_id VARCHAR(64) NOT NULL,
  user_id    BIGINT      NOT NULL,
  create_time DATETIME   DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (session_id)
) ENGINE=InnoDB COMMENT='AI 会话记忆清理补偿队列';

DROP TABLE IF EXISTS ai_tool_call_log;
CREATE TABLE ai_tool_call_log (
  id          BIGINT      NOT NULL AUTO_INCREMENT,
  session_id  VARCHAR(64) DEFAULT NULL,
  user_id     BIGINT      DEFAULT NULL,
  tool_name   VARCHAR(64) NOT NULL,
  args        VARCHAR(1000) DEFAULT NULL COMMENT '脱敏后的入参',
  success     TINYINT     DEFAULT 1,
  cost_ms     INT         DEFAULT 0,
  error_msg   VARCHAR(500) DEFAULT NULL,
  create_time DATETIME    DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  KEY idx_tool (tool_name),
  KEY idx_time (create_time)
) ENGINE=InnoDB COMMENT='工具调用日志（看板：工具命中率/失败率）';

DROP TABLE IF EXISTS ai_kb_index_job;
CREATE TABLE ai_kb_index_job (
  id            BIGINT      NOT NULL AUTO_INCREMENT,
  job_type      VARCHAR(16) NOT NULL COMMENT 'INDEX_DOC/REBUILD_DOC/REBUILD_ALL',
  doc_id        BIGINT      DEFAULT NULL,
  status        VARCHAR(16) NOT NULL DEFAULT 'PENDING' COMMENT 'PENDING/RUNNING/SUCCESS/FAILED',
  attempts      INT         NOT NULL DEFAULT 0,
  max_attempts  INT         NOT NULL DEFAULT 3,
  next_run_time DATETIME    NOT NULL DEFAULT CURRENT_TIMESTAMP COMMENT '退避重试的最早执行时间',
  error         VARCHAR(500) DEFAULT NULL,
  revision      BIGINT      DEFAULT NULL COMMENT '创建任务时文档的 revision，用于丢弃过期任务',
  created_by    BIGINT      DEFAULT NULL,
  create_time   DATETIME    NOT NULL DEFAULT CURRENT_TIMESTAMP,
  start_time    DATETIME    DEFAULT NULL,
  finish_time   DATETIME    DEFAULT NULL,
  PRIMARY KEY (id),
  KEY idx_kb_job_ready (status, next_run_time),
  KEY idx_kb_job_doc (doc_id)
) ENGINE=InnoDB COMMENT='知识库索引任务队列';

DROP TABLE IF EXISTS ai_retrieval_log;
CREATE TABLE ai_retrieval_log (
  id               BIGINT       NOT NULL AUTO_INCREMENT,
  session_id       VARCHAR(64)  DEFAULT NULL,
  request_id       VARCHAR(64)  DEFAULT NULL,
  user_id          BIGINT       NOT NULL,
  question         VARCHAR(1000) NOT NULL,
  rewritten_queries TEXT        DEFAULT NULL COMMENT 'JSON 数组',
  rewrites         TINYINT      NOT NULL DEFAULT 0,
  hits             MEDIUMTEXT   DEFAULT NULL COMMENT 'JSON：每个候选的各路排名、重排分、判定',
  kept_chunk_ids   TEXT         DEFAULT NULL COMMENT 'JSON 数组',
  web_fallback     TINYINT      NOT NULL DEFAULT 0,
  web_sources      TEXT         DEFAULT NULL COMMENT 'JSON 数组',
  grounded         TINYINT      DEFAULT NULL COMMENT '1 有据 / 0 有无据内容 / NULL 未自检',
  timings          TEXT         DEFAULT NULL COMMENT 'JSON：各步耗时',
  prompt_tokens    INT          DEFAULT NULL,
  completion_tokens INT         DEFAULT NULL,
  latency_ms       INT          NOT NULL DEFAULT 0,
  create_time      DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  KEY idx_retrieval_session (session_id),
  KEY idx_retrieval_time (create_time),
  KEY idx_retrieval_web (web_fallback)
) ENGINE=InnoDB COMMENT='AI 检索日志';

-- ============================================================
-- 七、推荐
-- ============================================================

DROP TABLE IF EXISTS user_behavior;
CREATE TABLE user_behavior (
  id          BIGINT      NOT NULL AUTO_INCREMENT,
  user_id     BIGINT      NOT NULL,
  car_id      BIGINT      NOT NULL,
  behavior    VARCHAR(20) NOT NULL COMMENT 'view/compare/favorite/appointment/order',
  weight      DECIMAL(4,2) DEFAULT 1.00,
  create_time DATETIME    DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  KEY idx_user_time (user_id, create_time),
  KEY idx_car (car_id)
) ENGINE=InnoDB COMMENT='用户行为埋点';

DROP TABLE IF EXISTS recommend_result;
CREATE TABLE recommend_result (
  id          BIGINT      NOT NULL AUTO_INCREMENT,
  user_id     BIGINT      NOT NULL,
  car_id      BIGINT      NOT NULL,
  score       DECIMAL(12,4) NOT NULL COMMENT 'UserCF 分数，权重已封顶后仍留足余量',
  reason      VARCHAR(100) DEFAULT NULL COMMENT '因为你收藏过 SUV',
  batch_date  DATE        DEFAULT NULL COMMENT '计算批次',
  PRIMARY KEY (id),
  UNIQUE KEY uk_user_car (user_id, car_id),
  KEY idx_user_score (user_id, score DESC)
) ENGINE=InnoDB COMMENT='离线推荐结果';

SET FOREIGN_KEY_CHECKS = 1;

-- ============================================================
-- 八、初始化数据
-- ============================================================
-- 种子账号保留固定 id 供示例商家/门店/车辆外键引用；口令是不可用占位符。
-- 本地演示由 DemoAccountInitializer 根据 .env 的随机 DEMO_ACCOUNT_PASSWORD 设置口令；
-- 不再在仓库或数据库中写入公开的 123456 口令与可复用 BCrypt 密文。
INSERT INTO sys_user (username, password, nickname, phone, role, status) VALUES
('admin', '!DISABLED!', '平台管理员', '13800000000', 'ADMIN', 1),
('merchant', '!DISABLED!', '星辰租车', '13800000001', 'MERCHANT', 1),
('user', '!DISABLED!', '测试租客', '13800000002', 'CUSTOMER', 1);

INSERT INTO merchant (user_id, name, license_no, legal_person, contact_phone, city_code, address, audit_status, status)
VALUES (2, '星辰租车（上海）', '91310000MA1FL0000X', '张星辰', '13800000001', '310100', '上海市浦东新区XX路88号', 1, 1);

INSERT INTO store (merchant_id, name, city_code, address, lng, lat, phone, support_return) VALUES
(1, '虹桥机场店', '310100', '上海市长宁区虹桥路2550号', 121.326000, 31.197000, '021-60000001', 1),
(1, '浦东陆家嘴店', '310100', '上海市浦东新区世纪大道100号', 121.505000, 31.239000, '021-60000002', 1);

INSERT INTO car_brand (name, initial, sort) VALUES
('宝马','B',1),('奔驰','B',2),('奥迪','A',3),('比亚迪','B',4),('特斯拉','T',5),('大众','D',6),('丰田','F',7);

INSERT INTO insurance_package (name, price, coverage, sort) VALUES
('基础保障', 0, '交强险 + 三者险 20 万，车辆损失自负 2000 元以内', 1),
('全面保障', 50, '交强险 + 三者险 100 万 + 车损全赔 + 玻璃轮胎，免折旧费', 2);

INSERT INTO sys_config (config_key, config_value, encrypted, remark) VALUES
('site.name', '星辰租车', 0, '站点名称'),
('site.logo', '', 0, 'Logo 地址'),
('site.login.cover', '', 0, '登录页封面'),
('ai.enabled', 'true', 0, 'AI 助手开关'),
('ai.model', 'deepseek-chat', 0, '对话模型'),
('ai.temperature', '0.3', 0, '温度'),
('ai.daily.limit', '200', 0, '单用户每日调用上限（AiRateLimiter 运行期读取，60s 刷新）'),
('ai.api.key', '', 1, 'API Key（加密存储）'),
('ai.system.prompt', '你是星辰租车的智能助手……', 0, '系统提示词');

INSERT INTO sensitive_word (word) VALUES ('代拍'),('刷单'),('套现');

-- 示例车辆（3 台）
INSERT INTO car (merchant_id, store_id, city_code, title, brand_id, category, plate_no, seat_num, gearbox, energy,
                 displacement, day_price, deposit, mileage, cover_img, tags, status, audit_status) VALUES
(1, 1, '310100', '宝马 3系 2023款 325Li M运动', 1, 3, '沪A·D8888', 5, 1, 1, '2.0T', 399.00, 3000.00, 28000, '', '免费取消,不限里程,含基础保险', 1, 1),
(1, 1, '310100', '比亚迪 汉 EV 2024款 冠军版', 4, 6, '沪A·F6666', 5, 1, 2, 'CLTC 605km', 269.00, 2000.00, 15000, '', '新能源,免费取消,含基础保险', 1, 1),
(1, 2, '310100', '别克 GL8 2023款 陆尊', 6, 5, '沪A·G7777', 7, 1, 1, '2.0T', 499.00, 4000.00, 42000, '', '7座,商务接待,免费取消', 1, 1);


-- ===== V10 已合入（新库自动执行） =====
SET FOREIGN_KEY_CHECKS = 0;

-- ---------- 1. 费用规则（规则驱动，可由管理端维护） ----------
DROP TABLE IF EXISTS fee_rule;
CREATE TABLE fee_rule (
  id          BIGINT       NOT NULL AUTO_INCREMENT,
  rule_type   VARCHAR(32)  NOT NULL COMMENT 'CANCEL/CHANGE/EARLY_RETURN/LATE_RETURN/ONE_WAY/PREP/ENERGY',
  rule_code   VARCHAR(64)  NOT NULL,
  name        VARCHAR(64)  NOT NULL,
  min_value   DECIMAL(12,2) NULL COMMENT '区间下界（含）',
  max_value   DECIMAL(12,2) NULL COMMENT '区间上界（不含），NULL 表示无穷',
  value       DECIMAL(12,2) NOT NULL COMMENT '金额/百分比/小时数，由 unit 解释',
  unit        VARCHAR(32)  NOT NULL COMMENT 'AMOUNT/PERCENT/PERCENT_OF_DAY/HOURS/AMOUNT_PER_PERCENT',
  sort        INT          NOT NULL DEFAULT 0,
  enabled     TINYINT      NOT NULL DEFAULT 1,
  description VARCHAR(255) DEFAULT NULL,
  update_time DATETIME     DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  UNIQUE KEY uk_fee_rule_type_code (rule_type, rule_code)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='费用与改退规则表';

INSERT IGNORE INTO fee_rule(rule_type, rule_code, name, min_value, max_value, value, unit, sort, description) VALUES
('CANCEL','CANCEL_GE48','取车前 48 小时以上取消',48,NULL,0,'PERCENT',10,'免收租金手续费'),
('CANCEL','CANCEL_24_48','取车前 24–48 小时取消',24,48,10,'PERCENT',20,'收取租金的 10%'),
('CANCEL','CANCEL_LT24','取车前 24 小时内取消',0,24,30,'PERCENT',30,'收取租金的 30%'),
('CHANGE','CHANGE_GE48','取车前 48 小时以上改期',48,NULL,0,'PERCENT',10,'免收改期服务费'),
('CHANGE','CHANGE_24_48','取车前 24–48 小时改期',24,48,5,'PERCENT',20,'按新租金的 5% 收取改期服务费'),
('CHANGE','CHANGE_LT24','取车前 24 小时内改期',0,24,10,'PERCENT',30,'按新租金的 10% 收取改期服务费'),
('EARLY_RETURN','EARLY_REFUND_PCT','提前还车退还比例',NULL,NULL,80,'PERCENT',10,'仅退还未使用整日租金及保险的 80%，作为提前退租服务费'),
('LATE_RETURN','LATE_GRACE_HOURS','超时宽限小时',NULL,NULL,2,'HOURS',10,'2 小时内免收超时费'),
('LATE_RETURN','LATE_MAX_HOURS','超时按小时计费上限',NULL,NULL,4,'HOURS',20,'超过 4 小时按整天租金计收'),
('LATE_RETURN','LATE_HOURLY_RATE','超时小时费率',NULL,NULL,25,'PERCENT_OF_DAY',30,'按日均租金的 25%/小时计收'),
('ONE_WAY','ONE_WAY_FEE','异地还车服务费',NULL,NULL,100,'AMOUNT',10,'跨门店还车固定费用'),
('PREP','CLEANING_FEE','深度清洁整备费',NULL,NULL,50,'AMOUNT',10,'还车检查标记为“脏污需整备”时从押金扣除'),
('ENERGY','ENERGY_FEE_FUEL_PCT','燃油差额每百分比',NULL,NULL,5,'AMOUNT_PER_PERCENT',10,'燃油车还车油量低于取车时，每低 1% 收费 5 元'),
('ENERGY','ENERGY_FEE_ELECTRIC_PCT','电量差额每百分比',NULL,NULL,2,'AMOUNT_PER_PERCENT',20,'新能源/混动车还车电量低于取车时，每低 1% 收费 2 元');

-- ---------- 2. 订单归档/结算字段、合同 PDF 字段已并入上面的基础表定义 ----------
-- ---------- 3. 自助取还车检查单与对象存储 ----------
DROP TABLE IF EXISTS vehicle_inspection;
CREATE TABLE vehicle_inspection (
  id           BIGINT       NOT NULL AUTO_INCREMENT,
  order_id     BIGINT       NOT NULL,
  type         VARCHAR(16)  NOT NULL COMMENT 'PICKUP/RETURN',
  submitter_id BIGINT       NOT NULL,
  mileage      INT          NOT NULL,
  energy_level INT          NOT NULL COMMENT '油量/电量百分比 0-100',
  cleanliness  VARCHAR(16)  NOT NULL DEFAULT 'CLEAN' COMMENT 'CLEAN/DIRTY',
  damage_flag  TINYINT      NOT NULL DEFAULT 0,
  damage_desc  VARCHAR(500) DEFAULT NULL,
  damage_amount DECIMAL(12, 2) NOT NULL DEFAULT 0.00 COMMENT '车损扣款金额（审核通过时确认，0–100000）',
  photo_count  INT          NOT NULL DEFAULT 0,
  status       VARCHAR(16)  NOT NULL DEFAULT 'PENDING' COMMENT 'PENDING/APPROVED/REJECTED',
  reviewer_id  BIGINT       DEFAULT NULL,
  review_remark VARCHAR(500) DEFAULT NULL,
  review_time  DATETIME     DEFAULT NULL,
  create_time  DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  KEY idx_inspection_order_type (order_id, type, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='自助取还车检查单';

DROP TABLE IF EXISTS inspection_photo;
CREATE TABLE inspection_photo (
  id           BIGINT       NOT NULL AUTO_INCREMENT,
  inspection_id BIGINT      NOT NULL,
  order_id     BIGINT       NOT NULL,
  category     VARCHAR(24)  NOT NULL COMMENT 'BODY/INTERIOR/DASHBOARD/ENERGY/DAMAGE/OTHER',
  object_key   VARCHAR(255) NOT NULL,
  origin_name  VARCHAR(255) NOT NULL,
  content_type VARCHAR(64)  NOT NULL,
  size_bytes   BIGINT       NOT NULL,
  sha256       CHAR(64)     NOT NULL,
  create_time  DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  KEY idx_photo_inspection (inspection_id),
  KEY idx_inspection_photo_object_key (object_key)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='检查单照片（对象存储元数据）';

DROP TABLE IF EXISTS inspection_staging;
CREATE TABLE inspection_staging (
  id           BIGINT       NOT NULL AUTO_INCREMENT,
  user_id      BIGINT       NOT NULL,
  order_id     BIGINT       NOT NULL,
  object_key   VARCHAR(255) NOT NULL COMMENT '暂存对象键 inspection-staging/{userId}/{uuid}.{ext}',
  size_bytes   BIGINT       NOT NULL,
  content_type VARCHAR(64)  NOT NULL,
  create_time  DATETIME     NOT NULL COMMENT '上传时间，清理任务据此判定 24h 过期',
  PRIMARY KEY (id),
  UNIQUE KEY uk_inspection_staging_object_key (object_key),
  KEY idx_inspection_staging_user (user_id),
  KEY idx_inspection_staging_order (order_id),
  KEY idx_inspection_staging_create_time (create_time)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='检查单照片暂存区（未提交的待还车照片）';

-- ---------- 5. 会员、成长值、积分、优惠券 ----------
DROP TABLE IF EXISTS member_level;
CREATE TABLE member_level (
  id               BIGINT       NOT NULL AUTO_INCREMENT,
  code             VARCHAR(24)  NOT NULL,
  name             VARCHAR(32)  NOT NULL,
  min_growth       INT          NOT NULL,
  discount_percent DECIMAL(5,2) NOT NULL DEFAULT 0 COMMENT '租金减免百分比',
  points_multiplier DECIMAL(4,2) NOT NULL DEFAULT 1,
  benefits         VARCHAR(255) DEFAULT NULL,
  sort             INT          NOT NULL DEFAULT 0,
  PRIMARY KEY (id),
  UNIQUE KEY uk_member_level_code (code)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='会员等级';

INSERT IGNORE INTO member_level(code,name,min_growth,discount_percent,points_multiplier,benefits,sort) VALUES
('NORMAL','普通会员',0,0,1.00,'基础权益',10),
('SILVER','白银会员',999,2,1.20,'租金 98 折、积分 1.2 倍',20),
('GOLD','黄金会员',4999,5,1.50,'租金 95 折、积分 1.5 倍',30),
('PLATINUM','铂金会员',9999,8,2.00,'租金 92 折、积分 2 倍',40);

DROP TABLE IF EXISTS user_member;
CREATE TABLE user_member (
  user_id      BIGINT       NOT NULL,
  level_code   VARCHAR(24)  NOT NULL DEFAULT 'NORMAL',
  growth       INT          NOT NULL DEFAULT 0,
  points       INT          NOT NULL DEFAULT 0,
  create_time  DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  update_time  DATETIME     DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  PRIMARY KEY (user_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='用户会员账户';

DROP TABLE IF EXISTS member_ledger;
CREATE TABLE member_ledger (
  id           BIGINT       NOT NULL AUTO_INCREMENT,
  user_id      BIGINT       NOT NULL,
  kind         VARCHAR(16)  NOT NULL COMMENT 'GROWTH/POINTS',
  change_value INT          NOT NULL,
  balance_after INT         NOT NULL,
  biz_type     VARCHAR(32)  NOT NULL,
  biz_id       VARCHAR(64)  NOT NULL,
  remark       VARCHAR(255) DEFAULT NULL,
  create_time  DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  UNIQUE KEY uk_member_ledger_biz (user_id, kind, biz_type, biz_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='成长值/积分不可变账本';

DROP TABLE IF EXISTS coupon_template;
CREATE TABLE coupon_template (
  id             BIGINT       NOT NULL AUTO_INCREMENT,
  code           VARCHAR(32)  NOT NULL,
  name           VARCHAR(64)  NOT NULL,
  amount         DECIMAL(12,2) NOT NULL,
  min_spend      DECIMAL(12,2) NOT NULL DEFAULT 0,
  valid_days     INT          NOT NULL DEFAULT 30,
  total_stock    INT          NOT NULL DEFAULT 0,
  claimed_count  INT          NOT NULL DEFAULT 0,
  per_user_limit INT          NOT NULL DEFAULT 1,
  status         TINYINT      NOT NULL DEFAULT 1,
  description    VARCHAR(255) DEFAULT NULL,
  create_time    DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  UNIQUE KEY uk_coupon_code (code)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='优惠券模板';

INSERT IGNORE INTO coupon_template(code,name,amount,min_spend,valid_days,total_stock,per_user_limit,status,description) VALUES
('NEW20','新人立减券',20.00,100.00,30,100000,1,1,'租赁总价满 100 元可用，领取后 30 天有效'),
('RENT50','长租立减券',50.00,500.00,30,100000,2,1,'租赁总价满 500 元可用，领取后 30 天有效'),
('VIP100','会员大额券',100.00,1500.00,45,50000,1,1,'租赁总价满 1500 元可用，领取后 45 天有效');

DROP TABLE IF EXISTS user_coupon;
CREATE TABLE user_coupon (
  id           BIGINT       NOT NULL AUTO_INCREMENT,
  user_id      BIGINT       NOT NULL,
  template_id  BIGINT       NOT NULL,
  status       VARCHAR(16)  NOT NULL DEFAULT 'UNUSED' COMMENT 'UNUSED/USED/EXPIRED',
  receive_time DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  expire_time  DATETIME     NOT NULL,
  use_time     DATETIME     DEFAULT NULL,
  order_id     BIGINT       DEFAULT NULL,
  PRIMARY KEY (id),
  KEY idx_user_coupon_user (user_id, status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='用户优惠券';

-- ---------- 6. 站内消息与售后工单（复用 report 作为车况/事故/投诉上报） ----------
DROP TABLE IF EXISTS service_ticket;
CREATE TABLE service_ticket (
  id             BIGINT       NOT NULL AUTO_INCREMENT,
  ticket_no      VARCHAR(40)  NOT NULL,
  user_id        BIGINT       NOT NULL,
  order_id       BIGINT       DEFAULT NULL,
  merchant_id    BIGINT       DEFAULT NULL,
  category       VARCHAR(24)  NOT NULL COMMENT 'COMPLAINT/RESCUE/ACCIDENT/VIOLATION/OTHER',
  priority       VARCHAR(16)  NOT NULL DEFAULT 'NORMAL' COMMENT 'LOW/NORMAL/HIGH/URGENT',
  title          VARCHAR(120) NOT NULL,
  content        VARCHAR(2000) NOT NULL,
  contact_phone  VARCHAR(32)  DEFAULT NULL,
  status         VARCHAR(16)  NOT NULL DEFAULT 'OPEN' COMMENT 'OPEN/PROCESSING/RESOLVED/CLOSED',
  handler_id     BIGINT       DEFAULT NULL,
  handle_remark  VARCHAR(1000) DEFAULT NULL,
  satisfaction   TINYINT      DEFAULT NULL,
  create_time    DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  update_time    DATETIME     DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  resolve_time   DATETIME     DEFAULT NULL,
  PRIMARY KEY (id),
  UNIQUE KEY uk_service_ticket_no (ticket_no),
  KEY idx_service_ticket_user (user_id, id),
  KEY idx_service_ticket_status (status, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='客服/救援/投诉工单';

DROP TABLE IF EXISTS service_ticket_reply;
CREATE TABLE service_ticket_reply (
  id          BIGINT       NOT NULL AUTO_INCREMENT,
  ticket_id   BIGINT       NOT NULL,
  sender_id   BIGINT       NOT NULL,
  sender_role VARCHAR(16)  NOT NULL COMMENT 'CUSTOMER/MERCHANT/ADMIN',
  content     VARCHAR(2000) NOT NULL,
  create_time DATETIME     NOT NULL DEFAULT CURRENT_TIMESTAMP,
  PRIMARY KEY (id),
  KEY idx_ticket_reply_ticket (ticket_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='工单沟通记录';

SET FOREIGN_KEY_CHECKS = 1;
