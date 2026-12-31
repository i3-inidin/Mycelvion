#!/usr/bin/env bash
# Runs the K03 policy test cases with the Cedar CLI (cedar-policy-cli 4.x).
# Usage: contracts/k03-policies/tests/run.sh   Licence: AGPL-3.0-only
set -euo pipefail
dir=$(cd "$(dirname "$0")" && pwd)
schema="$dir/../../k03-policy.cedarschema"
policies=$(mktemp); ctx=$(mktemp); trap 'rm -f "$policies" "$ctx"' EXIT
cat "$dir"/../*.cedar > "$policies"
# A warning means a rule that can never apply, which is a mistake too.
cedar validate --deny-warnings --schema "$schema" --schema-format cedar --policies "$policies" >/dev/null
fail=0
# Here every rule applies, as if all operator features were on, so nobody looks at the last column.
while IFS=$'\t' read -r expected name principal action resource context _; do
  [[ "$expected" == \#* || -z "$expected" ]] && continue
  printf '%s' "$context" > "$ctx"
  out=$(cedar authorize --schema "$schema" --schema-format cedar --policies "$policies" \
        --entities "$dir/entities.json" --principal "Mycelvion::$principal" \
        --action "Mycelvion::Action::\"$action\"" --resource "Mycelvion::$resource" \
        --context "$ctx" </dev/null 2>&1 || true)
  got=$(grep -m1 -E "^(ALLOW|DENY)" <<< "$out" || true)
  if [[ "$got" == "$expected" ]]; then
    echo "ok    $name"
  else
    echo "FAIL  $name (got ${got:-no answer})"
    # Without an answer the schema, the entities or the question are at fault, and so is every case.
    if [[ -z "$got" ]]; then printf '%s\n' "$out"; exit 1; fi
    fail=1
  fi
done < "$dir/cases.tsv"
exit $fail
