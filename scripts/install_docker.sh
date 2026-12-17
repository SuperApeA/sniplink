#!/bin/bash
set -euo pipefail

echo "========== 0. 环境检查 =========="
if [ "$(id -u)" -ne 0 ]; then
    echo "请用 root 或 sudo 执行此脚本"; exit 1
fi
. /etc/os-release
echo "系统: $PRETTY_NAME"

echo "========== 1. 安装必要系统工具 =========="
apt-get update
apt-get install -y ca-certificates curl gnupg

echo "========== 2. 卸载旧版本 Docker（安全处理） =========="
for pkg in docker.io docker-compose docker-doc podman-docker containerd runc; do
    if dpkg -l "$pkg" 2>/dev/null | grep -q "^ii"; then
        echo "卸载 $pkg"
        apt-get remove -y "$pkg" || true
    fi
done

echo "========== 3. 添加 Docker GPG 公钥（清华源） =========="
install -m 0755 -d /etc/apt/keyrings
curl -fsSL https://mirrors.tuna.tsinghua.edu.cn/docker-ce/linux/ubuntu/gpg \
    | gpg --dearmor --yes -o /etc/apt/keyrings/docker.gpg
chmod a+r /etc/apt/keyrings/docker.gpg

echo "========== 4. 写入软件源（传统 .list 格式，兼容性最好） =========="
echo "deb [arch=$(dpkg --print-architecture) signed-by=/etc/apt/keyrings/docker.gpg] \
https://mirrors.tuna.tsinghua.edu.cn/docker-ce/linux/ubuntu \
$(. /etc/os-release && echo "$VERSION_CODENAME") stable" \
    > /etc/apt/sources.list.d/docker.list

echo "========== 5. 安装 Docker 及插件 =========="
apt-get update
apt-get install -y docker-ce docker-ce-cli containerd.io \
    docker-buildx-plugin docker-compose-plugin

echo "========== 6. 配置镜像加速源 =========="
mkdir -p /etc/docker
# 注意：如果是阿里云、腾讯云、华为云服务器，会对每个云服务器配一个专属的registry-mirrors，可以去对应云厂商指南查询
tee /etc/docker/daemon.json > /dev/null <<'EOF'
{
    "registry-mirrors": [
        "https://docker.1ms.run",
        "https://docker.xuanyuan.me",
        "https://docker.m.daocloud.io",
        "https://docker.1panel.live",
        "https://hub.rat.dev"
    ]
}
EOF

systemctl daemon-reload
systemctl enable docker
systemctl restart docker

echo "========== 7. 验证 =========="
docker --version
echo "----- 已生效的镜像源 -----"
docker info 2>/dev/null | grep -A 5 "Registry Mirrors" || echo "⚠️ 未检测到镜像源，请检查 daemon.json"

# 可选：把当前 sudo 用户加入 docker 组（免 sudo）
if [ -n "${SUDO_USER:-}" ]; then
    usermod -aG docker "$SUDO_USER"
    echo "已将用户 $SUDO_USER 加入 docker 组，请重新登录或执行 'newgrp docker' 生效"
fi

echo "========================================="
echo "Docker 安装完成！"
echo "========================================="