#!/usr/bin/env bash
set -euo pipefail

# 在 qiyuor2/labs 仓库根目录运行此脚本
if [ ! -d ".git" ]; then
  echo "请在 git 仓库根目录（qiyuor2/labs）下执行此脚本。"
  exit 1
fi

mkdir -p apps/shinkansen-gps .github/workflows

if [ -d "proxy-rules" ] && [ ! -d "apps/proxy-rules" ]; then
  echo "正在移动 proxy-rules -> apps/proxy-rules ..."
  git mv proxy-rules apps/proxy-rules
else
  echo "跳过移动 proxy-rules（目录不存在或已在 apps/proxy-rules）。"
fi

echo ""
echo "目录准备完成！接下来请："
echo "1. 将原型或你的前端项目放入 apps/shinkansen-gps/"
echo "2. 从压缩包的 ci/ 目录复制对应的 yml 到 .github/workflows/pages.yml"
echo "3. git add . && git commit && git push"
echo "4. 在 Vercel 将 proxy-rules 的 Root Directory 修改为 apps/proxy-rules"
echo "5. 在 GitHub 仓库 Settings -> Pages 将 Source 设为 GitHub Actions"
