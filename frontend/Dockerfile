# Node 24 LTS；Nginx 1.30 稳定版（1.28 已于 2026-04-14 结束支持）
# 基础镜像固定 digest，保证同一提交重复构建使用相同上游内容
FROM docker.m.daocloud.io/library/node:24-alpine@sha256:deb5d6677935319519001805859a80efb24b45a7e9e291f574809f3b938eba6f AS build
# 本地演示账号快捷填充信息（生产构建保持默认空/关闭，不写入仓库源码）
ARG VITE_DEMO_ACCOUNTS_ENABLED=false
ARG VITE_DEMO_PASSWORD=
ENV VITE_DEMO_ACCOUNTS_ENABLED=${VITE_DEMO_ACCOUNTS_ENABLED} \
    VITE_DEMO_PASSWORD=${VITE_DEMO_PASSWORD}
WORKDIR /app
COPY package*.json ./
RUN npm config set registry https://registry.npmmirror.com && npm ci
COPY . .
RUN npm run build

FROM docker.m.daocloud.io/library/nginx:1.30.9-alpine@sha256:83cc137be6094da4a311e2882a048eb15d463ff06250f4c05dd611d27468bdce
# 非 root 运行：使用自定义主配置（pid / 临时目录在 /tmp），监听 8080，compose 映射宿主机 8090
COPY nginx.main.conf /etc/nginx/nginx.conf
COPY nginx.conf /etc/nginx/conf.d/default.conf
COPY --from=build --chown=nginx:nginx /app/dist /usr/share/nginx/html
EXPOSE 8080
USER nginx
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=5 \
    CMD wget -q -O /dev/null http://127.0.0.1:8080/ || exit 1
ENTRYPOINT ["nginx", "-g", "daemon off;"]
