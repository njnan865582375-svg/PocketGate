#!/bin/bash
# 打 PocketGate 的 APK。
# 依赖：go、javac(JDK8+)、aapt、dalvik-exchange(dx)、zipalign、apksigner
# android.jar 路径用 ANDROID_JAR 指定，默认找 /tmp/asdk/android.jar
set -eu
cd "$(dirname "$0")"

ANDROID_JAR="${ANDROID_JAR:-/tmp/asdk/android.jar}"
[ -f "$ANDROID_JAR" ] || { echo "缺少 android.jar: $ANDROID_JAR"; exit 1; }

OUT="build"
ABI="arm64-v8a"
APK_NAME="PocketGate-${1:-debug}.apk"

rm -rf "$OUT"
mkdir -p "$OUT/gen" "$OUT/obj" "$OUT/apk/lib/$ABI"

echo "== 1/7 编译 Go 网关 =="
GO_SRC="$(cd .. && pwd)"
SO="$(pwd)/$OUT/apk/lib/$ABI/libpocketgate.so"
( cd "$GO_SRC" && CGO_ENABLED=0 GOOS=android GOARCH=arm64 \
  go build -buildmode=pie -trimpath -ldflags "-s -w" -o "$SO" . )
ls -lh "$SO" | awk '{print "   "$5}'

echo "== 2/7 生成 R.java =="
aapt package -f -m \
  -J "$OUT/gen" \
  -M AndroidManifest.xml \
  -S res \
  -I "$ANDROID_JAR"

echo "== 3/7 编译 Java =="
javac -source 8 -target 8 -nowarn -encoding UTF-8 \
  -classpath "$ANDROID_JAR" \
  -d "$OUT/obj" \
  $(find src "$OUT/gen" -name '*.java') 2>&1 | grep -v 'bootstrap class path' || true

echo "== 4/7 转 dex =="
dalvik-exchange --dex --output="$OUT/apk/classes.dex" "$OUT/obj" 2>&1 | tail -3
ls -lh "$OUT/apk/classes.dex" | awk '{print "   "$5}'

echo "== 5/7 打包资源 =="
aapt package -f \
  -M AndroidManifest.xml \
  -S res \
  -I "$ANDROID_JAR" \
  -F "$OUT/unsigned.apk"

echo "== 6/7 合并 dex 与 so =="
python3 - "$OUT" <<'PY'
import sys, zipfile, os, shutil
out = sys.argv[1]
src = os.path.join(out, 'apk')
tmp = os.path.join(out, 'merged.apk')
with zipfile.ZipFile(os.path.join(out, 'unsigned.apk')) as base, \
     zipfile.ZipFile(tmp, 'w', zipfile.ZIP_DEFLATED) as dst:
    for zi in base.infolist():
        dst.writestr(zi, base.read(zi))
    # dex 压缩
    dst.writestr('classes.dex', open(os.path.join(src,'classes.dex'),'rb').read(), zipfile.ZIP_DEFLATED)
    # so 必须不压缩，且对齐后才能被系统当可执行文件加载
    so = os.path.join(src,'lib','arm64-v8a','libpocketgate.so')
    dst.writestr('lib/arm64-v8a/libpocketgate.so', open(so,'rb').read(), zipfile.ZIP_STORED)
print('   合并完成')
PY
rm -f "$OUT/unsigned.apk"

echo "== 7/7 对齐 + 签名 =="
zipalign -f -p 4 "$OUT/merged.apk" "$OUT/aligned.apk"

KS="$HOME/.pocketgate/pocketgate.keystore"
if [ ! -f "$KS" ]; then
  mkdir -p "$(dirname "$KS")"
  keytool -genkeypair -v -keystore "$KS" -alias pocketgate \
    -keyalg RSA -keysize 2048 -validity 10000 \
    -storepass pocketgate -keypass pocketgate \
    -dname "CN=PocketGate, O=DSH, C=CN" >/dev/null 2>&1
  echo "   已生成签名证书"
fi

apksigner sign \
  --ks "$KS" --ks-pass pass:pocketgate --key-pass pass:pocketgate \
  --v1-signing-enabled true --v2-signing-enabled true --v3-signing-enabled true \
  --out "$APK_NAME" "$OUT/aligned.apk" 2>&1 | tail -3 || {
    echo "   三级签名失败，退回 v1+v2"
    apksigner sign --ks "$KS" --ks-pass pass:pocketgate --key-pass pass:pocketgate \
      --v1-signing-enabled true --v2-signing-enabled true \
      --out "$APK_NAME" "$OUT/aligned.apk"
  }

apksigner verify --print-certs "$APK_NAME" 2>&1 | head -4
ls -lh "$APK_NAME" | awk '{print "APK: "$5"  "$9}'
