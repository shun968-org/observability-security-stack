#!/usr/bin/env bash
set -euo pipefail

# examples/otel-go のパッケージの依存の向きを検査する。
#
# 決まり(CLAUDE.md の「アーキテクチャ」):
# - パッケージは業務ごとに切る(cmd/lambda、cmd/migrate、internal/auth、internal/user、internal/order、internal/httpapi、internal/platform)。
# - 依存は内向き。業務のパッケージ同士は互いを呼ばない(許可した組だけが例外)。
# - package main は cmd/ の下だけに置く。
#
# 使い方: scripts/check-go-layering.sh

root="$(cd "$(dirname "$0")/.." && pwd)"
dir="$root/examples/otel-go"
module="example.com/orders-api"

violations=0
report() {
  echo "NG: $1" >&2
  violations=$((violations + 1))
}

# パッケージごとに、import してよい同じモジュール内のパッケージ(空白区切り)。
# 空なら、同じモジュール内のパッケージはどれも import してはいけない。
allowed_for() {
  case "$1" in
    internal/auth)      echo "internal/user" ;;
    internal/user)      echo "internal/platform" ;;
    internal/order)     echo "" ;;
    internal/platform)  echo "" ;;
    internal/httpapi)   echo "internal/auth internal/user internal/order" ;;
    cmd/lambda)         echo "internal/auth internal/user internal/order internal/httpapi internal/platform" ;;
    cmd/migrate)        echo "internal/platform" ;;
    *)                  echo "__unknown__" ;;
  esac
}

# import ブロックの中から、このモジュールの import を「ファイル:行 パッケージ」で出す。
internal_imports() {
  awk -v module="$module" '
    /^import \(/ { in_block = 1; next }
    in_block && /^\)/ { in_block = 0; next }
    in_block && $0 ~ "\"" module "/" {
      line = $0
      sub(/^[ \t]*/, "", line)
      sub(/[ \t]*\/\/.*$/, "", line)
      gsub(/"/, "", line)
      sub(module "/", "", line)
      print FILENAME ":" FNR " " line
    }
  ' "$1"
}

while IFS= read -r file; do
  rel="${file#"$dir"/}"
  pkgdir="$(dirname "$rel")"

  # package main は cmd/ の下だけ。
  if grep -q '^package main$' "$file" && [[ "$pkgdir" != cmd/* ]]; then
    report "$rel: package main は cmd/ の下にだけ置く"
  fi

  # internal/ の下のファイルは、上の表にあるパッケージのどれかに入れる。
  if [[ "$pkgdir" == internal/* ]]; then
    allowed="$(allowed_for "$pkgdir")"
    if [[ "$allowed" == "__unknown__" ]]; then
      report "$rel: 知らないパッケージ($pkgdir)。決まりの表に足すこと"
      continue
    fi
  else
    allowed="$(allowed_for "$pkgdir")"
    [[ "$allowed" == "__unknown__" ]] && continue
  fi

  while IFS= read -r entry; do
    [[ -z "$entry" ]] && continue
    where="${entry%% *}"
    target="${entry##* }"
    # 同じパッケージ内のファイルは対象外(import に現れないが念のため)。
    [[ "$target" == "$pkgdir" ]] && continue
    ok=0
    for a in $allowed; do
      [[ "$a" == "$target" ]] && ok=1
    done
    if [[ "$ok" -eq 0 ]]; then
      report "$where: $pkgdir から $target を import している(許可: ${allowed:-なし})"
    fi
  done < <(internal_imports "$file")
done < <(find "$dir" -name '*.go' -not -path '*/vendor/*' | sort)

if [[ "$violations" -gt 0 ]]; then
  echo "" >&2
  echo "依存の向きは CLAUDE.md の「アーキテクチャ」を参照する。" >&2
  exit 1
fi
echo "OK: Go のパッケージの依存の向きに違反はない"
