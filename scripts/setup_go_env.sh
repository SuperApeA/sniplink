#!/bin/bash
set -e # 任何一条命令执行失败（返回非 0 状态码），脚本就立刻终止运行，全称是 set -o errexit

echo "Updating apt sources..."
sudo apt update

echo "Installing Go(1.22)..."
# 默认会安装到目录/usr/lib/go-1.22
sudo apt install -y -q golang-1.22

echo "Setting up Go proxy..."
/usr/lib/go-1.22/bin/go env -w GO111MODULE=on
/usr/lib/go-1.22/bin/go env -w GOPROXY=https://goproxy.cn,direct

# 添加软链接到 /usr/local/bin，使其全局可用
echo "Linking Go binaries to /usr/local/bin..."
ln -sf /usr/lib/go-1.22/bin/go /usr/local/bin/go
ln -sf /usr/lib/go-1.22/bin/go /usr/local/bin/gofmt

echo "Installing build-essential (make, gcc, g++)..."
sudo apt install -y build-essential -y

echo "Environment setup complete! Run 'go version' to verify."
go version