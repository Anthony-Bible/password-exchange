#!/usr/bin/env bash
# Build and audit the Lean proofs in a pinned container.
#
#   tests/formal/run.sh            build, axiom audit, vector + drift checks
#   tests/formal/run.sh --breaks   also check every break variant builds (proves its counterexample)
#   tests/formal/run.sh --vectors  regenerate vectors/vectors.json from the model
#
# Local runs use podman. FORMAL_HOST=beast runs the same Containerfile with docker
# over SSH (beast has docker, not podman); FORMAL_SSH overrides the SSH target.
set -euo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
repo="$(git -C "$here" rev-parse --show-toplevel)"
image="localhost/pwx-formal:lean-4.36.0"
mode="check"
case "${1:-}" in
  --breaks) mode="breaks" ;;
  --vectors) mode="vectors" ;;
  "") ;;
  *) echo "usage: $0 [--breaks|--vectors]" >&2; exit 2 ;;
esac

fail() { echo "FAIL: $*" >&2; exit 1; }

# 1. No escape hatches in the proof sources (breaks included).
if grep -rnE '\bsorry\b|\bsorryAx\b|\badmit\b|^\s*axiom\s|native_decide|bv_decide|decide \+native|implemented_by|extern' \
    "$here/lean/PasswordExchange" "$here/lean/PasswordExchange.lean" "$here/breaks"; then
  fail "escape hatch found in proof sources (see lines above)"
fi

# 2. Drift: warn when a covered Go file changed after its recorded sync commit.
while IFS=$'\t' read -r model gofile sha; do
  [[ -z "$model" || "$model" == \#* ]] && continue
  if ! git -C "$repo" cat-file -e "$sha^{commit}" 2>/dev/null; then
    echo "WARN: sync commit $sha for $model is not in this repository" >&2
    continue
  fi
  changes="$(git -C "$repo" log --oneline "$sha..HEAD" -- "$gofile")"
  dirty="$(git -C "$repo" status --porcelain -- "$gofile")"
  if [[ -n "$changes" || -n "$dirty" ]]; then
    echo "WARN: $gofile changed since sync commit $sha of $model; re-check the model:" >&2
    [[ -n "$changes" ]] && echo "$changes" | sed 's/^/        /' >&2
    [[ -n "$dirty" ]] && echo "        (uncommitted changes)" >&2
  fi
done < "$here/sync.tsv"

# 3. The script that runs inside the container, in /w = tests/formal.
inner='set -euo pipefail
cd /w/lean
lake build 2>&1 | tail -n 40
test "${PIPESTATUS[0]}" -eq 0
lake env lean PasswordExchange/Audit.lean > /tmp/audit.txt 2>&1 || { cat /tmp/audit.txt; exit 1; }
cat /tmp/audit.txt
n=$(grep -c "depends on axioms\|does not depend on any axioms" /tmp/audit.txt || true)
want=$(grep -c "^#print axioms" PasswordExchange/Audit.lean)
[ "$n" -eq "$want" ] || { echo "FAIL: audit printed $n results, expected $want"; exit 1; }
bad=$(tr "\n" " " < /tmp/audit.txt | grep -o "depends on axioms: \[[^]]*\]" | sed "s/.*\[//; s/\]//" | tr "," "\n" \
      | sed "s/ //g" | grep -vxE "propext|Classical.choice|Quot.sound" || true)
[ -z "$bad" ] || { echo "FAIL: disallowed axioms: $bad"; exit 1; }
echo "OK: $n theorems audited; only propext / Classical.choice / Quot.sound"
lake exe gen-vectors > /tmp/vectors.json
if [ "${MODE}" = vectors ]; then cp /tmp/vectors.json /w/vectors/vectors.json; echo "wrote vectors/vectors.json"
else cmp -s /tmp/vectors.json /w/vectors/vectors.json || { echo "FAIL: vectors/vectors.json is stale; run run.sh --vectors"; exit 1; }
     echo "OK: vectors/vectors.json matches the model"; fi
if [ "${MODE}" = breaks ]; then
  for f in /w/breaks/*.lean; do
    echo "break: $(basename "$f")"
    lake env lean "$f" > /tmp/break.txt 2>&1 || { cat /tmp/break.txt; echo "FAIL: break $(basename "$f") does not build"; exit 1; }
    cat /tmp/break.txt
    grep -q "depends on axioms\|does not depend on any axioms" /tmp/break.txt \
      || { echo "FAIL: break $(basename "$f") prints no axiom audit"; exit 1; }
    bad=$(tr "\n" " " < /tmp/break.txt | grep -o "depends on axioms: \[[^]]*\]" | sed "s/.*\[//; s/\]//" | tr "," "\n" \
          | sed "s/ //g" | grep -vxE "propext|Classical.choice|Quot.sound" || true)
    [ -z "$bad" ] || { echo "FAIL: break $(basename "$f") uses disallowed axioms: $bad"; exit 1; }
  done
  echo "OK: every break variant proves its counterexample"
fi'

if [[ "${FORMAL_HOST:-}" == "" ]]; then
  podman build -q -t "$image" -f "$here/Containerfile" "$here" >/dev/null
  podman run --rm -e MODE="$mode" -v "$here:/w" "$image" bash -c "$inner"
else
  target="${FORMAL_SSH:-$FORMAL_HOST}"
  [[ "$FORMAL_HOST" == beast && -z "${FORMAL_SSH:-}" ]] && target="100.67.39.76"
  scratch="pwx-formal-scratch"
  rsync -a --delete --exclude 'lean/.lake' "$here/" "$target:$scratch/"
  ssh "$target" "cd $scratch && docker build -q -t $image -f Containerfile . >/dev/null && \
    docker run --rm -e MODE=$mode -v \"\$PWD:/w\" $image bash -c $(printf '%q' "$inner")"
  if [[ "$mode" == vectors ]]; then
    rsync -a "$target:$scratch/vectors/vectors.json" "$here/vectors/vectors.json"
  fi
fi
