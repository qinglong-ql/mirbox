#!/usr/bin/env bash
# Mirbox 一键构建：主程序 + 右键扩展（可选）+ 安装器
#
# 前置：
#   1) Go 1.22+
#   2) vendor/ 里有第三方二进制（见 scripts/fetch-assets.ps1）
#   3) 可选：mingw-w64 g++（重新编译右键扩展时用）
set -e
ROOT="$(cd "$(dirname "$0")" && pwd)"
cd "$ROOT"

# 优先使用随仓库的 Go（若存在），否则用环境里的
if [ -x "$ROOT/_gotool/go/bin/go" ] || [ -x "$ROOT/_gotool/go/bin/go.exe" ]; then
  export GOROOT="$ROOT/_gotool/go"
  export PATH="$GOROOT/bin:$PATH"
elif [ -n "$GOROOT" ]; then
  GP="$GOROOT"
  if command -v cygpath >/dev/null 2>&1; then GP="$(cygpath -u "$GOROOT")"; fi
  export PATH="$GP/bin:$PATH"
fi
GO="$(command -v go || true)"
if [ -z "$GO" ]; then
  echo "找不到 go：请安装 Go 1.22+ 或设置 GOROOT" >&2
  exit 1
fi

# 第三方二进制检查
for f in 7z.dll Mirbox7z.exe MirboxZpaq.exe winfsp.msi; do
  if [ ! -f "vendor/$f" ]; then
    echo "缺少 vendor/$f —— 先运行 scripts/fetch-assets.ps1" >&2
    exit 1
  fi
done

# 版本号：VERSION=0.1.2 bash build.sh（会注入到主程序，用于更新检查）
VERSION="${VERSION:-0.1.4}"

export CGO_ENABLED=0
export GOFLAGS="-mod=mod"

mkdir -p build
cd src
"$GO" build -ldflags "-s -w -H windowsgui -X main.appVersion=$VERSION" -o "$ROOT/build/Mirbox.exe" .
cd "$ROOT"
cp -f assets/mirbox.ico build/ 2>/dev/null || true
cp -f assets/mirbox.png build/ 2>/dev/null || true
echo "built: build/Mirbox.exe"

# ── 右键扩展（有 g++ 就重编，否则用仓库里预编译的）────────────────────────────
if command -v g++ >/dev/null 2>&1; then
  ( cd shell-ext && g++ -shared -O2 -o "$ROOT/build/MirboxMenu.dll" mirboxmenu.cpp \
      -lole32 -loleaut32 -luuid -lshlwapi -static-libgcc -static-libstdc++ )
  echo "built: build/MirboxMenu.dll"
elif [ ! -f build/MirboxMenu.dll ]; then
  echo "缺少 build/MirboxMenu.dll，且没有 g++：请安装 mingw-w64 或从 Release 取预编译的 dll" >&2
  exit 1
fi

# ── 安装器打包 ────────────────────────────────────────────────────────────────
for f in 7z.dll Mirbox7z.exe MirboxZpaq.exe winfsp.msi; do
  cp -f "vendor/$f" src/setup/payload/
done
cp -f build/Mirbox.exe       src/setup/payload/Mirbox.exe
cp -f build/MirboxMenu.dll   src/setup/payload/MirboxMenu.dll
cp -f assets/mirbox.ico      src/setup/payload/Mirbox.ico
cp -f README.md              src/setup/payload/README.md

# 版本戳 = 主程序的 sha256；安装器据此让已装版本原地升级。
if command -v sha256sum >/dev/null 2>&1; then
  HASH="$(sha256sum src/setup/payload/Mirbox.exe | awk '{print $1}')"
else
  WINPATH="$(cygpath -w "$ROOT/src/setup/payload/Mirbox.exe" 2>/dev/null || echo 'src\setup\payload\Mirbox.exe')"
  HASH="$(powershell.exe -NoProfile -Command "(Get-FileHash '$WINPATH' -Algorithm SHA256).Hash.ToLower()" | tr -d '\r\n ')"
fi
if [ -z "$HASH" ]; then
  echo "无法计算版本哈希" >&2
  exit 1
fi
printf '%s' "$HASH" > src/setup/payload/version.txt

# 载荷固实压缩：9 个散文件 → 约 3.8MB，安装器体积省一半。
# 7-Zip 控制台版遇到中文路径会解析失败，所以 cd 进去用相对路径。
# 注意：必须「cd 进 payload 目录」再打包，归档内条目才是根级文件名；
# 若从上层打 'payload\*'，归档里会多一层 payload\ 目录，安装器解完后
# 只看到这个目录、逐文件复制逻辑被跳过，会「安装成功但什么都没装」。
Z7="$ROOT/vendor/Mirbox7z.exe"
( cd src/setup/payload && rm -f ../payload.7z && \
  "$Z7" a -t7z -m0=BCJ2 -m1=LZMA2:d64m -m2=LZMA2 -m3=LZMA2 \
        -mb0:1 -mb0s1:2 -mb0s2:3 -ms=on -bso0 -bsp0 \
        ../payload.7z * )
cp -f src/setup/payload/Mirbox7z.exe src/setup/extractor.exe
# extractor 是精简版 7z.exe，必须带 7z.dll 才能解 LZMA2/BCJ2；安装器会把它写到临时目录。
cp -f vendor/7z.dll src/setup/7z.dll

( cd src/setup && "$GO" build -ldflags "-s -w -H windowsgui" -o "$ROOT/build/MirboxSetup.exe" . )
echo "built: build/MirboxSetup.exe"
