#!/usr/bin/env bash
# Hygiene checks, compiler check, linter, and unit tests for the Blood rewrite.
set -euo pipefail

repo_root="$(cd "$(dirname "$0")/.." && pwd)"
blood_dir="$repo_root/blood"
blood_bin="${BLOOD_BIN:-blood}"
do_build=0

for arg in "$@"; do
  case "$arg" in
    --build)
      do_build=1
      ;;
    -h|--help)
      echo "usage: $0 [--build]"
      exit 0
      ;;
    *)
      echo "check-blood: unknown argument: $arg" >&2
      exit 2
      ;;
  esac
done

if [ ! -d "$blood_dir" ]; then
  echo "check-blood: missing directory: $blood_dir" >&2
  exit 1
fi

fail=0

# 0. Verify embedded dashboard web assets are up to date.
if command -v python3 >/dev/null 2>&1; then
  python3 "$repo_root/scripts/gen-blood-web-assets.py" --check || fail=1
fi

# 1. Static hygiene and security checks on non-test Blood sources.
for f in "$blood_dir"/*.blood; do
  base="$(basename "$f")"
  case "$base" in
    *_tests.blood)
      continue
      ;;
  esac

  filtered="$(grep -nEv '^[[:space:]]*//' "$f" || true)"

  if grep -qE '"/tmp(/|")|'\''/tmp(/|'\'')|[^[:alnum:]_]/tmp/' <<< "$filtered"; then
    echo "check-blood: forbidden /tmp path in $base:" >&2
    grep -E '"/tmp(/|")|'\''/tmp(/|'\'')|[^[:alnum:]_]/tmp/' <<< "$filtered" >&2 || true
    fail=1
  fi

  if grep -qE 'std\.sys\.command\("((/usr)?(/local)?/s?bin/)?sudo"|\[[[:space:]]*"((/usr)?(/local)?/s?bin/)?sudo"' <<< "$filtered"; then
    echo "check-blood: forbidden sudo execution in $base:" >&2
    grep -E 'std\.sys\.command\("((/usr)?(/local)?/s?bin/)?sudo"|\[[[:space:]]*"((/usr)?(/local)?/s?bin/)?sudo"' <<< "$filtered" >&2 || true
    fail=1
  fi

  if grep -qE '(^|[^[:alnum:]_])dbg\(' <<< "$filtered"; then
    echo "check-blood: leftover dbg() call in $base:" >&2
    grep -E '(^|[^[:alnum:]_])dbg\(' <<< "$filtered" >&2 || true
    fail=1
  fi
done

# 2. Enforce minimal pure-Blood dependency policy in blood/package.blood.
pkg_file="$blood_dir/package.blood"
if [ ! -f "$pkg_file" ]; then
  echo "check-blood: missing $pkg_file" >&2
  exit 1
fi

if grep -qE 'allow_ffi[[:space:]]*:[[:space:]]*true' "$pkg_file"; then
  echo "check-blood: allow_ffi: true is forbidden in blood/package.blood" >&2
  fail=1
fi

dep_lines="$(awk '/^[[:space:]]*deps:[[:space:]]*\[/,/^[[:space:]]*\]/' "$pkg_file" | grep -cE 'Dep[[:space:]]*\{' || true)"
dep_names="$(awk '/^[[:space:]]*deps:[[:space:]]*\[/,/^[[:space:]]*\]/' "$pkg_file" | sed -nE 's/.*name:[[:space:]]*"([^"]+)".*/\1/p')"
dep_count=0
while IFS= read -r dep; do
  if [ -z "$dep" ]; then
    continue
  fi
  dep_count=$((dep_count + 1))
  case "$dep" in
    yaml|tar)
      ;;
    *)
      echo "check-blood: unapproved dependency in blood/package.blood: $dep" >&2
      fail=1
      ;;
  esac
done <<< "$dep_names"
if [ "$dep_lines" -ne "$dep_count" ]; then
  echo "check-blood: could not parse all Dep entries in blood/package.blood (saw $dep_lines, parsed $dep_count)" >&2
  fail=1
fi

if [ "$fail" -ne 0 ]; then
  exit 1
fi

# 3. Check, lint, test, and optionally build sequentially (single-writer store lock).
if ! command -v "$blood_bin" >/dev/null 2>&1; then
  echo "check-blood: blood binary not found: $blood_bin" >&2
  exit 1
fi

cd "$blood_dir"
"$blood_bin" check
"$blood_bin" lint
"$blood_bin" test --all-reaching

if [ "$do_build" -eq 1 ]; then
  mkdir -p "$repo_root/bin"
  "$blood_bin" build -o "$repo_root/bin/bernie-blood"
fi
