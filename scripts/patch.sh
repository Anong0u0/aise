#!/usr/bin/env bash
# 產生 build/go.mod，編譯時加 -modfile=build/go.mod。它只多改 ultraviolet 一行：Windows 上連續輸入時，
# 還沒收走的內容會被下一批蓋掉，拖曳選字偶爾因此沒複製到。上游修好就刪掉這支
set -euo pipefail
cd "$(dirname "$0")/.."
mod=github.com/charmbracelet/ultraviolet
file=terminal_reader_windows.go
go mod download "$mod"
src=$(go list -m -f '{{.Dir}}' "$mod")
copy=build/ultraviolet-$(go list -m -f '{{.Version}}' "$mod")
mkdir -p "$copy"
cp -r "$src/." "$copy"
chmod -R u+w "$copy"
sed 's/case readc <- buf\.Bytes():/case readc <- bytes.Clone(buf.Bytes()):/' "$src/$file" > "$copy/$file"
! cmp -s "$src/$file" "$copy/$file" || { echo "$file changed upstream, check whether this patch is still needed" >&2; exit 1; }
cp go.mod go.sum build/
go mod edit -replace "$mod=./$copy" build/go.mod
