#!/usr/bin/env bash
set -euo pipefail

# ビルドした SPA のファイルサイズを検査する(検証項目 R13)。
# 静的配信は「サイズ × 回数」で費用が決まるので、平均 100 KB 以下、1 ファイル 1 MB 以下に保つ
# (docs/abuse-and-cost.md)。平均は、実際に送る gzip 後のサイズで見る。
#
# 使い方: scripts/check-web-size.sh  (npm run build のあとに実行する)

dist="$(cd "$(dirname "$0")/.." && pwd)/examples/web/dist"
max_file=$((1024 * 1024))
max_average=$((100 * 1024))

total=0
count=0
failed=0
while IFS= read -r -d '' f; do
  raw="$(wc -c < "$f")"
  zipped="$(gzip -c "$f" | wc -c)"
  printf '%9d バイト(gzip %8d) %s\n' "$raw" "$zipped" "${f#"$dist"/}"
  if [ "$raw" -gt "$max_file" ]; then
    echo "NG: ${f#"$dist"/} が 1 MB を超えている" >&2
    failed=1
  fi
  total=$((total + zipped))
  count=$((count + 1))
done < <(find "$dist" -type f -print0)

if [ "$count" -eq 0 ]; then
  echo "NG: $dist にファイルがない。先に npm run build を実行する" >&2
  exit 1
fi
average=$((total / count))
echo "平均(gzip 後): $average バイト、$count ファイル"
if [ "$average" -gt "$max_average" ]; then
  echo "NG: 平均が 100 KB を超えている" >&2
  failed=1
fi
exit "$failed"
