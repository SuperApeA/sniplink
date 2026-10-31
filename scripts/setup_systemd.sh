#!/bin/bash
set -e

# 颜色定义
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
RED='\033[0;31m'
NC='\033[0m'

# 1. 检查权限
if [ "$EUID" -ne 0 ]; then
  echo -e "${RED}❌ 请使用 root 权限运行此脚本: sudo bash scripts/setup_systemd.sh${NC}"
  exit 1
fi

# 2. 极其关键的修改：自动获取脚本所在目录的上一级（即项目根目录）
# 无论你在哪个目录下执行这个脚本，这行代码都能精准定位到项目路径
SCRIPT_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
PROJECT_DIR=$(dirname "$SCRIPT_DIR")

SERVICE_FILE="/etc/systemd/system/sniplink.service"

echo -e "${YELLOW}=== 开始配置 sniplink systemd 服务 ===${NC}"
echo -e "项目绝对路径: ${PROJECT_DIR}"

# 3. 检查 .env 文件
if [ ! -f "${PROJECT_DIR}/.env" ]; then
  echo -e "${RED}❌ 未找到 .env 文件！请先在项目根目录创建 .env 并参照.env.example设置好密码等变量。${NC}"
  exit 1
fi

# 4. 生成 systemd 服务文件
echo -e "${YELLOW}-> 正在生成 systemd 服务文件...${NC}"
cat > "$SERVICE_FILE" <<EOF
[Unit]
Description=sniplink High-Concurrency URL Shortener
Documentation=https://sniplink.de5.net
After=network.target docker.service
Requires=docker.service

[Service]
WorkingDirectory=${PROJECT_DIR}
ExecStart=/usr/bin/docker compose up -d
ExecStop=/usr/bin/docker compose down
ExecReload=/usr/bin/docker compose restart
Type=oneshot
RemainAfterExit=yes
Restart=on-failure
RestartSec=5s

[Install]
WantedBy=multi-user.target
EOF

# 5. 重新加载并启动
echo -e "${YELLOW}-> 重新加载 systemd 配置...${NC}"
systemctl daemon-reload

echo -e "${YELLOW}-> 设置开机自启...${NC}"
systemctl enable sniplink.service >/dev/null 2>&1

echo -e "${YELLOW}-> 启动 sniplink 服务...${NC}"
systemctl restart sniplink.service

# 6. 验证状态
echo -e "${YELLOW}-> 检查服务状态...${NC}"
sleep 3
systemctl status sniplink.service --no-pager

echo -e "${GREEN}✅ 部署完成！${NC}"
echo -e "你可以使用以下命令管理服务："
echo -e "  查看状态: ${YELLOW}sudo systemctl status sniplink${NC}"
echo -e "  重启服务: ${YELLOW}sudo systemctl restart sniplink${NC}"
echo -e "  停止服务: ${YELLOW}sudo systemctl stop sniplink${NC}"