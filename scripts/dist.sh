#!/usr/bin/env bash
# 編出六個平台的下載檔到 dist/，LICENSE 後面接上編進去的字型、Go 和套件的授權
set -euo pipefail
cd "$(dirname "$0")/.."
scripts/patch.sh
export CGO_ENABLED=0
out=$PWD/dist
mkdir -p "$out"
notice() { printf '\n%s\n%s\n\n' "$(printf '=%.0s' {1..80})" "$1" && cat "$2"; }
# 檔名照 uname 的寫法，安裝指令才能自己選對檔
for target in linux/amd64/Linux-x86_64 linux/arm64/Linux-aarch64 darwin/amd64/Darwin-x86_64 darwin/arm64/Darwin-arm64 windows/amd64/Windows-x86_64 windows/arm64/Windows-arm64; do
  IFS=/ read -r GOOS GOARCH name <<< "$target"
  export GOOS GOARCH
  name=aise-$name
  work=$(mktemp -d)
  go build -modfile=build/go.mod -trimpath -ldflags="-s -w" -o "$work/" .
  cp LICENSE "$work/"
  for f in licenses/fusion-pixel/*; do notice "Fusion Pixel Font: $(basename "$f")" "$f"; done >> "$work/LICENSE"
  notice Go "$(go env GOROOT)/LICENSE" >> "$work/LICENSE"
  # sqlite 另外附的是沒編進來的、公有領域的，或跟其他套件重複的；memory 的 LOGO 是圖片
  go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Dir}}{{end}}{{end}}' . | sort -u | while read -r mod dir; do
    files=$(find "$dir" -maxdepth 1 -type f \( -iname 'licen[sc]e*' -o -iname 'copying*' -o -iname 'notice*' \) ! -path '*/sqlite@*/LICENSE-*' ! -name LICENSE-LOGO | sort)
    [ -n "$files" ] || { echo "$mod has no license file" >&2; exit 1; }
    for f in $files; do notice "$mod: $(basename "$f")" "$f"; done
  done >> "$work/LICENSE"
  if [ "$GOOS" = windows ]; then
    (cd "$work" && zip -qr "$out/$name.zip" ./*)
  else
    (cd "$work" && tar --owner=0 --group=0 -czf "$out/$name.tar.gz" -- *) # 不含 . 這一筆，解壓才不會改到對方資料夾的權限
  fi
done
cd "$out" && sha256sum aise-* > checksums.txt
