#!/bin/bash
# afrp-web Docker 容器更新脚本
# 用法：ssh root@<服务器IP> 'bash -s' < deploy.sh
#
# 面板端口只绑回环地址，升级时保留原有的面板口令环境变量。

set -e

# 镜像，可由环境变量覆盖（例如 pull.afrp.net/afrp/afrp:1.4.1）
IMAGE="${IMAGE:-afrp/afrp:latest}"

echo "=== 更新 afrp-web 容器 ==="
echo "当前时间: $(date)"
echo "目标镜像: ${IMAGE}"

# 先把旧容器上的面板口令取下来，升级后继续用同一套账号
read_env() {
  docker inspect afrp-web --format "{{range .Config.Env}}{{println .}}{{end}}" 2>/dev/null \
    | grep "^$1=" | head -n 1 | cut -d= -f2-
}
WEB_USER="${AFRP_WEB_USER:-$(read_env AFRP_WEB_USER)}"
WEB_PASSWORD="${AFRP_WEB_PASSWORD:-$(read_env AFRP_WEB_PASSWORD)}"

# 停止并删除旧容器
echo "1. 停止旧容器..."
docker stop afrp-web 2>/dev/null || true
docker rm afrp-web 2>/dev/null || true

# 拉取镜像
echo "2. 拉取镜像..."
docker pull "${IMAGE}"

# 启动新容器
echo "3. 启动新容器..."
RUN_ARGS=(
  --name afrp-web
  --restart unless-stopped
  -p 127.0.0.1:8000:8000
  -p 127.0.0.1:7400:7400
  -v afrp-data:/data
)
if [ -n "${WEB_USER}" ]; then
  RUN_ARGS+=(-e "AFRP_WEB_USER=${WEB_USER}")
fi
if [ -n "${WEB_PASSWORD}" ]; then
  RUN_ARGS+=(-e "AFRP_WEB_PASSWORD=${WEB_PASSWORD}")
fi
docker run -d "${RUN_ARGS[@]}" "${IMAGE}"

echo "4. 检查容器状态..."
docker ps | grep afrp-web

echo "5. 确认配置卷已挂载..."
docker inspect afrp-web --format '{{json .Mounts}}'

echo ""
echo "=== 更新完成 ==="
echo "面板只监听本机，用 SSH 隧道访问：ssh -L 8000:127.0.0.1:8000 root@<服务器IP>"
echo "浏览器打开 http://127.0.0.1:8000 登录验证"
