#!/bin/sh
# M9-05 / §15.7: check, build, package, sign, scan and record one trial release.
# Runs on the release build host (Linux x86_64 with Docker for the edge runtime).
#
#   make release VERSION=x.y.z
#
# Environment:
#   CDN_LICENSE_VERIFY_KEY  license center public verification key, compiled into the master
#   CDN_LICENSE_URL         license center address written into install-master.sh
#   CDN_RELEASE_KEY_FILE    seller release signing key (Ed25519 PKCS#8 PEM, mode 0600)
#   CDN_FILEBEAT            Filebeat tarball; downloaded from Elastic when unset
#   CDN_MINIMUM_UPGRADE_VERSION  oldest master that may upgrade online (default 0.0.0)
#   CDN_RELEASE_SKIP_CHECK  1 skips make check for a rehearsal; the record says so
set -eu
umask 022
repo_dir=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
filebeat_version=9.5.4

fail() { printf '%s\n' "$*" >&2; exit 1; }
step() { printf '== %s\n' "$*"; }

version=${VERSION:-}
[ -n "$version" ] || fail 'usage: make release VERSION=x.y.z'
case "$version" in [!0-9]*|*[!0-9A-Za-z._+-]*) fail 'Invalid VERSION' ;; esac
[ -n "${CDN_LICENSE_VERIFY_KEY:-}" ] || fail 'CDN_LICENSE_VERIFY_KEY is required: without it the master cannot be activated'
[ -n "${CDN_LICENSE_URL:-}" ] || fail 'CDN_LICENSE_URL is required'
[ -n "${CDN_RELEASE_KEY_FILE:-}" ] && [ -f "$CDN_RELEASE_KEY_FILE" ] || fail 'CDN_RELEASE_KEY_FILE is required'
key_file=$(CDPATH= cd -- "$(dirname -- "$CDN_RELEASE_KEY_FILE")" && pwd)/$(basename -- "$CDN_RELEASE_KEY_FILE")
output=$repo_dir/dist/release/$version
[ ! -e "$output" ] || fail "$output already exists; a release is never overwritten"
[ -z "$(git -C "$repo_dir" status --porcelain --untracked-files=no)" ] || fail 'commit or remove local changes first: a release is built from committed code'
commit=$(git -C "$repo_dir" rev-parse HEAD)

if [ "${CDN_RELEASE_SKIP_CHECK:-}" = 1 ]; then
  check_result='未运行（CDN_RELEASE_SKIP_CHECK=1）'
else
  step 'make check'
  make -C "$repo_dir" check
  check_result='通过'
fi

step 'build programs and portals'
VERSION="$version" "$repo_dir/scripts/build.sh"

step 'edge runtime'
python3 "$repo_dir/edge/build/runtime.py"
runtime=$repo_dir/dist/edge/cdn-openresty-$(cat "$repo_dir/edge/VERSION")-linux-amd64.tar.gz
[ -f "$runtime" ] || fail "edge runtime missing: $runtime"

filebeat=${CDN_FILEBEAT:-}
if [ -z "$filebeat" ]; then
  step "Filebeat $filebeat_version"
  name=filebeat-$filebeat_version-linux-x86_64.tar.gz
  filebeat=$repo_dir/dist/cache/$name
  if [ ! -f "$filebeat" ]; then
    mkdir -p "$repo_dir/dist/cache"
    base=https://artifacts.elastic.co/downloads/beats/filebeat/$name
    curl -fsSL --proto '=https' -o "$filebeat.part" "$base"
    curl -fsSL --proto '=https' -o "$filebeat.sha512" "$base.sha512"
    [ "$(sha512sum "$filebeat.part" | cut -d ' ' -f1)" = "$(cut -d ' ' -f1 "$filebeat.sha512")" ] ||
      fail 'Filebeat digest mismatch'
    mv "$filebeat.part" "$filebeat"
  fi
fi
[ -f "$filebeat" ] || fail "Filebeat tarball missing: $filebeat"
filebeat=$(CDPATH= cd -- "$(dirname -- "$filebeat")" && pwd)/$(basename -- "$filebeat")

mkdir -p "$repo_dir/dist"
work=$(mktemp -d "$repo_dir/dist/.release-work.XXXXXX")
trap 'rm -rf "$work"' EXIT

step 'installer files and third party licenses'
mkdir "$work/share" "$work/licenses"
for file in install.py generate.py es_firewall.py cdn-master-api.service cdn-master-task.service \
  cdn-master-es-firewall.socket cdn-master-es-firewall-request.service cdn-master-es-firewall-restore.service; do
  cp "$repo_dir/deploy/master/$file" "$work/share/$file"
done
cp -R "$repo_dir/deploy/master/configs" "$work/share/configs"
pnpm --dir "$repo_dir/frontend/admin/vue-vben" licenses list --prod --json \
  --filter @vben/web-antd --filter @cdn/user > "$work/web-licenses.json"
python3 "$repo_dir/scripts/release-licenses.py" --web-json "$work/web-licenses.json" \
  --program "$repo_dir/dist/cdn-master" --program "$repo_dir/dist/cdn-agent" --program "$repo_dir/dist/cdn-monitor" \
  --output "$work/licenses/THIRD-PARTY.txt"

step 'package and sign'
go -C "$repo_dir/backend" run ./tools/release build \
  -version "$version" -minimum-upgrade-version "${CDN_MINIMUM_UPGRADE_VERSION:-0.0.0}" -published-at "$(date -u +%Y-%m-%dT%H:%M:%SZ)" -license-url "$CDN_LICENSE_URL" \
  -master "$repo_dir/dist/cdn-master" -agent "$repo_dir/dist/cdn-agent" -monitor "$repo_dir/dist/cdn-monitor" \
  -openresty "$runtime" -filebeat "$filebeat" \
  -installer "$repo_dir/deploy/master/install-master.sh" -share "$work/share" -licenses "$work/licenses" \
  -key "$key_file" -output "$work/upload"
openssl pkey -in "$key_file" -pubout -out "$work/release-public.pem"
go -C "$repo_dir/backend" run ./tools/release verify -dir "$work/upload" -public "$work/release-public.pem"

step 'artifact scan'
python3 "$repo_dir/scripts/release-scan.py" "$work/upload"

mkdir -p "$repo_dir/dist/release"
mv "$work/upload" "$output"
record=$repo_dir/dist/release/$version-gates.md
cat > "$record" <<EOF
# 发行 $version 门禁记录

提交 $commit；生成时间 $(date -u +%Y-%m-%dT%H:%M:%SZ)；渠道 trial。

| 第 15.7 节门禁 | 结果 |
| --- | --- |
| make check | $check_result |
| 产物扫描（私钥、.env、测试凭据、调试符号） | 通过 |
| 干净安装、重复安装、卸载 | 未执行，须在虚拟机手工完成并记录 |
| 升级 | 未执行（M9-02 未完成） |
| 节点注册到计量入账的链路 | 未执行，须在虚拟机手工完成并记录 |
| 授权激活、校验、只读 | 自动化用例随 make check；虚拟机核对未执行 |
| 性能（第 17.3 节） | 已推迟（U-108） |
| 混淆与自校验 | 未做（M9-04） |

结论：只能发布到 trial 渠道。
EOF

step "release $version ready"
printf 'Upload every file in %s to the license center.\nGate record: %s\n' "$output" "$record"
