"""运行期共享状态（模型 / 外层图）。

保持单一 dict，方便测试替换模型与图；main.state 与此为同一个对象。
"""
state: dict = {"model": None, "graph": None}
