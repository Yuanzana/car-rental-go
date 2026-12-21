#!/bin/sh
set -eu

# 镜像与健康探针均以非 root 的 app 用户运行；命名卷首次挂载由 Docker 继承镜像目录属主。
exec "$@"
