#!/bin/bash
# 全平台编译打包——产物格式对齐 release/<版本>/ 发行目录规范：
#   techfunway-medcare-v<版本>-{linux,macos}-{amd64,arm64}.tar.gz
#   techfunway-medcare-v<版本>-windows-amd64.zip
#   docker-compose.yml（镜像 tag 钉死当前版本）/ docker-compose.latest.yml
#   CHANGELOG.md / screenshots/（图片与截图只保留目录形式，不打压缩包；来源 docs/screenshots/demo/）
# 飞牛 fpk 由 scripts/build-fnpack-local.sh 单独产出（顺序：先 build-all，再 fnpack）。
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
cd "$ROOT_DIR"

# 把 zip 里的时间戳、权限、扩展字段等打包机元数据固定（对齐 rental 参考实现：
# 对外发行的包不应带上打包机的账号与修改时间）。
sanitize_zip_metadata() {
  local archive=$1
  python3 - "$archive" <<'PY'
import os
import sys
import zipfile

archive = sys.argv[1]
tmp = archive + ".sanitized"
with zipfile.ZipFile(archive, "r") as src, zipfile.ZipFile(tmp, "w", zipfile.ZIP_DEFLATED) as dst:
    dst.comment = b""
    for info in src.infolist():
        name = info.filename
        basename = name.rsplit("/", 1)[-1]
        if basename == ".DS_Store" or basename.startswith("._"):
            continue
        clean = zipfile.ZipInfo(name, date_time=(1980, 1, 1, 0, 0, 0))
        clean.compress_type = zipfile.ZIP_DEFLATED
        clean.create_system = 0
        clean.external_attr = 0x10 if info.is_dir() else 0x20
        clean.internal_attr = 0
        clean.extra = b""
        clean.comment = b""
        dst.writestr(clean, src.read(info))
os.replace(tmp, archive)
PY
}

APP_NAME="medcare"
PKG_PREFIX="techfunway-medcare"
VERSION=$(cat VERSION | tr -d "v\n")
BUILD_TIME=$(date +%Y-%m-%dT%H:%M:%S)
GIT_COMMIT=$(git rev-parse --short HEAD 2>/dev/null || echo "unknown")
LDFLAGS="-X smallgo/server/version.Version=$VERSION -X smallgo/server/version.BuildTime=$BUILD_TIME -X smallgo/server/version.GitCommit=$GIT_COMMIT -X smallgo/server/version.AppName=$APP_NAME"

# go 构建缓存：HOME 可能被重定向到不可写目录，显式给一个可写缓存
export GOCACHE="${GOCACHE:-/tmp/gocache-medcare}"

echo "Building frontend..."
cd web && npm ci >/dev/null && npm run build >/dev/null && cd ..

echo "Copying frontend..."
rm -rf server/static/dist
mkdir -p server/static
cp -r web/dist server/static/dist

# 发行目录统一带 v 前缀（与 release/v<版本>/ 约定、fpk 产物一致）
BUILD_DIR="release/v$VERSION"
rm -rf "$BUILD_DIR"
mkdir -p "$BUILD_DIR"

PLATFORMS=(
  "linux/amd64"
  "linux/arm64"
  "darwin/amd64"
  "darwin/arm64"
  "windows/amd64"
)

for PLATFORM in "${PLATFORMS[@]}"; do
  IFS="/" read -r GOOS GOARCH <<< "$PLATFORM"
  # 产物文件名里的系统名：Go 的 GOOS 叫 darwin，但用户只认 macos，
  # 产物一律写成 macos（2026-12-02 用户定调，全部应用统一）。
  LABEL="${GOOS/darwin/macos}"
  OUTPUT_NAME="$PKG_PREFIX-v$VERSION-$LABEL-$GOARCH"

  echo "Building $OUTPUT_NAME..."

  if [ "$GOOS" = "linux" ]; then
    # 本机 zig cc 交叉编译，**不再用 Docker 编译 Go**（2026-12-06 用户定调）：
    # Apple Silicon 上 docker --platform linux/amd64 走 QEMU，go build 会随机 SIGSEGV。
    # Docker 只用于镜像构建（build-docker*）。
    if [ -z "${ZIG:-}" ]; then
      for cand in "$ROOT_DIR"/../tmp/tools/zig-*/zig "$HOME/tools/zig/zig" "$(command -v zig 2>/dev/null || true)"; do
        if [ -x "$cand" ]; then ZIG="$cand"; break; fi
      done
    fi
    if [ -z "${ZIG:-}" ] || [ ! -x "$ZIG" ]; then
      echo "错误：未找到 zig（brew install zig，或设 ZIG=/path/to/zig）" >&2
      exit 1
    fi
    export GOCACHE="${GOCACHE:-$ROOT_DIR/../tmp/tools/go-build-cache}"
    export ZIG_GLOBAL_CACHE_DIR="${ZIG_GLOBAL_CACHE_DIR:-$ROOT_DIR/../tmp/tools/zig-cache}"
    export ZIG_LOCAL_CACHE_DIR="${ZIG_LOCAL_CACHE_DIR:-$ROOT_DIR/../tmp/tools/zig-cache-local}"
    mkdir -p "$GOCACHE" "$ZIG_GLOBAL_CACHE_DIR" "$ZIG_LOCAL_CACHE_DIR"
    case "$GOARCH" in
      amd64) ZIG_TARGET="x86_64-linux-musl" ;;
      arm64) ZIG_TARGET="aarch64-linux-musl" ;;
      *) echo "错误：不支持的 Linux 架构：$GOARCH" >&2; exit 1 ;;
    esac
    ( cd "$ROOT_DIR/server" && \
      CGO_ENABLED=1 GOOS=linux GOARCH="$GOARCH" CC="$ZIG cc -target $ZIG_TARGET" \
        go build -ldflags "${LDFLAGS} -extldflags -static" -o "${APP_NAME}-linux-${GOARCH}" . )
    # 容器内产物名是 medcare-linux-<arch>，重命名成发行用的带版本名
    mv "server/$APP_NAME-linux-$GOARCH" "server/$OUTPUT_NAME"
  elif [ "$GOOS" = "windows" ]; then
    # Windows 必须开 CGO（SQLite 驱动是 mattn/go-sqlite3），用 mingw-w64 编真二进制。
    if ! command -v x86_64-w64-mingw32-gcc >/dev/null 2>&1; then
      echo "错误：未找到 x86_64-w64-mingw32-gcc，请先安装：brew install mingw-w64"
      exit 1
    fi
    cd server
    CGO_ENABLED=1 GOOS=$GOOS GOARCH=$GOARCH CC=x86_64-w64-mingw32-gcc \
      go build -ldflags "$LDFLAGS -extldflags -static" -o "$OUTPUT_NAME.exe" .
    cd "$ROOT_DIR"
  else
    cd server
    CGO_ENABLED=1 GOOS=$GOOS GOARCH=$GOARCH go build -ldflags "$LDFLAGS" -o "$OUTPUT_NAME" .
    cd "$ROOT_DIR"
  fi

  mkdir -p "$BUILD_DIR/$OUTPUT_NAME"

  if [ "$GOOS" = "windows" ]; then
    cp "server/$OUTPUT_NAME.exe" "$BUILD_DIR/$OUTPUT_NAME/$APP_NAME.exe"
    rm "server/$OUTPUT_NAME.exe"
    # Windows 用户不熟悉命令行：直接双击 medcare.exe 没有交互引导，很容易以为
    # 「程序没反应」。包内带上 setup/启动/停止三个中文入口脚本与使用说明
    # （app-setup 规范：启动.bat 首次进 setup，已配置时 start --open）。
    if [ -d scripts/windows ]; then
      cp scripts/windows/启动.bat scripts/windows/setup.bat scripts/windows/停止.bat scripts/windows/使用说明.txt "$BUILD_DIR/$OUTPUT_NAME/"
      # bat 必须 CRLF（仓库里已按 CRLF 存放，这里再兜一次，防止编辑器改成 LF）。
      python3 - "$BUILD_DIR/$OUTPUT_NAME" <<'PY'
from pathlib import Path
import sys
for name in ['启动.bat', 'setup.bat', '停止.bat']:
    p = Path(sys.argv[1]) / name
    data = p.read_bytes().replace(b'\r\n', b'\n').replace(b'\n', b'\r\n')
    p.write_bytes(data)
PY
    fi
  else
    cp "server/$OUTPUT_NAME" "$BUILD_DIR/$OUTPUT_NAME/$APP_NAME"
    rm "server/$OUTPUT_NAME"
    # macOS / Linux 包带五个守护入口脚本，并保留可执行权限（tar 会打包权限位）。
    if [ -d scripts/unix ]; then
      cp scripts/unix/*.sh "$BUILD_DIR/$OUTPUT_NAME/"
      chmod +x "$BUILD_DIR/$OUTPUT_NAME"/*.sh
    fi
  fi

  cp -r server/static/dist "$BUILD_DIR/$OUTPUT_NAME/www"
  find "$BUILD_DIR/$OUTPUT_NAME" -name ".DS_Store" -delete

  cd "$ROOT_DIR/$BUILD_DIR"
  if [ "$GOOS" = "windows" ]; then
    # 中文文件名（启动.bat / 使用说明.txt）必须带 UTF-8 标志位，否则 Windows
    # 资源管理器解压出来是乱码；Info-ZIP 的 zip 不置这个标志，改用 mkzip.py。
    python3 "$ROOT_DIR/scripts/mkzip.py" . "$OUTPUT_NAME"
    sanitize_zip_metadata "$OUTPUT_NAME.zip"
  else
    COPYFILE_DISABLE=1 tar czf "$OUTPUT_NAME.tar.gz" "$OUTPUT_NAME"
  fi
  cd "$ROOT_DIR"

  rm -rf "$BUILD_DIR/$OUTPUT_NAME"
  echo "Built $OUTPUT_NAME"
done

# ---- 随发行分发的部署文件与更新日志 ----
echo "Copying release extras..."
sed "s|techfunways/medcare:latest|techfunways/medcare:v$VERSION|g" \
  deploy/docker-compose.yml > "$BUILD_DIR/docker-compose.yml"
cp deploy/docker-compose.latest.yml "$BUILD_DIR/docker-compose.latest.yml"
cp CHANGELOG.md "$BUILD_DIR/CHANGELOG.md"

# 把 README 用的展示图随发行目录一起发出去，让 release/<版本>/ 自包含。
# 跟踪的真相来源是 docs/screenshots/（README 引用它们），根目录的 screenshots/ 不入库。
if [ -d docs/screenshots/demo ] && [ -n "$(ls -A docs/screenshots/demo 2>/dev/null)" ]; then
  rm -rf "$BUILD_DIR/screenshots"
  mkdir -p "$BUILD_DIR/screenshots"
  cp docs/screenshots/demo/*.png "$BUILD_DIR/screenshots/"
  # 图片与截图只保留目录形式，不再打成压缩包（2026-12-05 用户定调，全部应用统一）：
  # 发行版也不上传图片压缩包，压缩包既占体积又和「发行版只发安装包与 Docker」冲突。
  echo "Copied screenshots"
fi

# 目录说明：告诉用户每个文件是什么、哪个能装飞牛（2026-12-02 实测有用户
# 把 docker-multiarch.oci.tar 当飞牛安装包导入，报「格式错误」）。
if [ -f "${ROOT_DIR}/scripts/RELEASE-README.txt" ]; then
  cp "${ROOT_DIR}/scripts/RELEASE-README.txt" "${BUILD_DIR}/"
fi

echo "All builds completed in $BUILD_DIR/"
ls -lh "$BUILD_DIR"
