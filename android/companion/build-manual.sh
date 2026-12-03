#!/bin/bash
# 手动编译 YousjPhone 伴侣 App：aapt2 + kotlinc + d8 + apksigner，不走 Gradle。
#
# 为什么不用 ./gradlew：沙箱里 Gradle daemon 起得来、监听正常，
# 但客户端每次 dispatch Build 后 0.4 秒就读到 EOF、daemon 随即退出
# （换 JDK 17/21、堆 512m/384m、--no-daemon、隔离 GRADLE_USER_HOME 都一样；
# 详见 README“已知问题”）。正常机器上请直接用 ./gradlew assembleDebug，
# 本脚本只是沙箱里的等价替代，产物与 Gradle 版一致（同包名、同 versionCode）。
set -euo pipefail

ROOT="$(cd "$(dirname "$0")" && pwd)"
SDK="${ANDROID_HOME:-$HOME/workspace/toolchain/android-sdk}"
BT="$SDK/build-tools/34.0.0"
AJAR="$SDK/platforms/android-34/android.jar"
CACHE="$HOME/workspace/toolchain/gradle-home/caches/modules-2/files-2.1"
KOTLINC_JAR="$(echo $CACHE/org.jetbrains.kotlin/kotlin-compiler-embeddable/2.2.20/*/kotlin-compiler-embeddable-2.2.20.jar)"
STDLIB="$(echo $CACHE/org.jetbrains.kotlin/kotlin-stdlib/2.2.20/*/kotlin-stdlib-2.2.20.jar)"
# 编译器启动还要 reflect/script-runtime/annotations；缓存里 reflect 只有 2.0.21，
# 与 2.2.20 编译器混用实测可跑（只用于 CLI 参数解析）。
REFLECT="$(echo $CACHE/org.jetbrains.kotlin/kotlin-reflect/2.0.21/*/kotlin-reflect-2.0.21.jar)"
SCRIPT_RT="$(echo $CACHE/org.jetbrains.kotlin/kotlin-script-runtime/2.2.20/*/kotlin-script-runtime-2.2.20.jar)"
ANNOT="$(echo $CACHE/org.jetbrains/annotations/23.0.0/*/annotations-23.0.0.jar)"
COROUTINES="$(echo $CACHE/org.jetbrains.kotlinx/kotlinx-coroutines-core-jvm/1.8.0/*/kotlinx-coroutines-core-jvm-1.8.0.jar)"
OUT="$ROOT/manual-build"

rm -rf "$OUT"
mkdir -p "$OUT/gen" "$OUT/classes" "$OUT/dex"

echo "== 1. aapt2 compile (res) =="
"$BT/aapt2" compile --dir "$ROOT/app/src/main/res" -o "$OUT/compiled-res.zip"

echo "== 2. aapt2 link (manifest + res -> base.apk, 生成 R.java) =="
"$BT/aapt2" link -o "$OUT/base.apk" \
  --manifest "$ROOT/app/src/main/AndroidManifest.xml" \
  -I "$AJAR" --java "$OUT/gen" --auto-add-overlay \
  --min-sdk-version 29 --target-sdk-version 34 \
  --version-code 1 --version-name 0.1.0 \
  "$OUT/compiled-res.zip"

echo "== 3. javac R.java =="
find "$OUT/gen" -name '*.java' > "$OUT/rjava.list"
javac --release 17 -cp "$AJAR" -d "$OUT/classes" @"$OUT/rjava.list"

echo "== 4. kotlinc (5 个源码文件) =="
# shellcheck disable=SC2046
java -Xmx512m -cp "$KOTLINC_JAR:$STDLIB:$REFLECT:$SCRIPT_RT:$ANNOT:$COROUTINES" org.jetbrains.kotlin.cli.jvm.K2JVMCompiler \
  -jvm-target 17 -cp "$AJAR:$STDLIB:$OUT/classes" -d "$OUT/classes" \
  $(find "$ROOT/app/src/main/java" -name '*.kt' | sort)

echo "== 5. d8 (classes + kotlin-stdlib -> dex) =="
# d8 不接受含 .kotlin_module 的裸目录输入，先把 classes 打成 jar 再喂给 d8。
(cd "$OUT/classes" && jar --create --file "$OUT/app-classes.jar" .)
"$BT/d8" --lib "$AJAR" --min-api 29 --output "$OUT/dex" "$OUT/app-classes.jar" "$STDLIB"

echo "== 6. dex 装进 APK =="
python3 - "$OUT/base.apk" "$OUT/dex/classes.dex" <<'EOF'
import sys, zipfile
apk, dex = sys.argv[1], sys.argv[2]
with zipfile.ZipFile(apk, 'a', zipfile.ZIP_DEFLATED) as z:
    z.write(dex, 'classes.dex')
print('added classes.dex to', apk)
EOF
# 万一方法数超了出现 classes2.dex，也一并装进
for extra in "$OUT"/dex/classes*.dex; do
  case "$extra" in
    *"/classes.dex") ;;
    *) python3 - "$OUT/base.apk" "$extra" <<'EOF'
import sys, zipfile
apk, dex = sys.argv[1], sys.argv[2]
with zipfile.ZipFile(apk, 'a', zipfile.ZIP_DEFLATED) as z:
    z.write(dex, dex.split('/')[-1])
print('added', dex.split('/')[-1], 'to', apk)
EOF
    ;;
  esac
done

echo "== 7. zipalign + 签名 =="
if [ ! -f "$OUT/debug.keystore" ]; then
  keytool -genkeypair -keystore "$OUT/debug.keystore" -storepass android \
    -keypass android -alias androiddebugkey -keyalg RSA -keysize 2048 \
    -validity 10000 -dname "CN=Android Debug,O=Android,C=US" 2>/dev/null
fi
"$BT/zipalign" -f 4 "$OUT/base.apk" "$OUT/app-debug-aligned.apk"
"$BT/apksigner" sign --ks "$OUT/debug.keystore" --ks-pass pass:android \
  --key-pass pass:android --out "$OUT/app-debug.apk" "$OUT/app-debug-aligned.apk"

echo "== 8. 校验 =="
"$BT/apksigner" verify --print-certs "$OUT/app-debug.apk"
"$BT/aapt2" dump badging "$OUT/app-debug.apk" | grep -E 'package:|sdkVersion|targetSdkVersion|application-label'
ls -la "$OUT/app-debug.apk"
