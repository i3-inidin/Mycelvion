#!/usr/bin/env bash
# Checks the file size limits of the coding guideline, chapter 2.1.
# Usage: tools/check-file-size.sh [file ...]   (no arguments: all tracked files)
# Exit code 1 if any file exceeds its hard limit; files at or above the target are reported as warnings.
set -euo pipefail

cd "$(git rev-parse --show-toplevel)"
exceptions_file="tools/size-exceptions.txt"

# Prints "<target> <hard limit>" for a path, or nothing if the path is exempt.
limits_for() {
  case "$1" in
    LICENSE | *.lock | *lock.json | *lock.yaml | go.sum) return ;;
    *.png | *.jpg | *.jpeg | *.gif | *.svg | *.ico | *.pdf | *.woff* | *.xlsx) return ;;
    contracts/*) echo "500 1000" ;;
    *) echo "300 500" ;;
  esac
}

is_exception() {
  [[ -f "$exceptions_file" ]] && grep -qE "^$1([[:space:]]|$)" "$exceptions_file"
}

if [[ $# -gt 0 ]]; then files=("$@"); else mapfile -t files < <(git ls-files); fi

failed=0
for file in "${files[@]}"; do
  [[ -f "$file" ]] || continue
  read -r target hard <<<"$(limits_for "$file")" || true
  [[ -n "${hard:-}" ]] || continue
  head -n 20 "$file" | grep -q '@generated' && continue
  lines=$(wc -l <"$file")
  if (( lines > hard )); then
    if is_exception "$file"; then
      echo "note: $file has $lines lines (limit $hard), listed in $exceptions_file"
    else
      echo "error: $file has $lines lines, hard limit is $hard (guideline 2.1)"
      failed=1
    fi
  elif (( lines > target )); then
    echo "warning: $file has $lines lines, target is $target (guideline 2.2: plan a split)"
  fi
done
exit "$failed"
