"""工具中文标签与枚举中文映射。"""

TOOL_LABELS = {
    "query_available_cars": "查询可租车辆",
    "get_car_detail": "查询车辆详情",
    "get_my_orders": "查询我的订单",
    "get_order_detail": "查询订单详情",
    "get_wallet": "查询钱包余额",
    "search_policy": "检索租车规则",
    "recommend_cars": "整理推荐车辆",
}

CATEGORY_LABELS = {1: "经济型", 2: "舒适型", 3: "豪华型", 4: "SUV", 5: "MPV", 6: "新能源"}
ENERGY_LABELS = {1: "汽油", 2: "纯电", 3: "混动"}
GEARBOX_LABELS = {1: "自动", 2: "手动"}
ORDER_STATUS_LABELS = {
    10: "待支付", 20: "待取车", 30: "租用中", 40: "待还车", 50: "已完成",
    60: "已取消", 70: "退款中", 80: "已退款", 90: "异常",
}
