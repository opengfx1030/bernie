#!/usr/bin/env bash
# Live check of `bernie-blood dash start|status|stop` with embedded web assets.
set -uo pipefail

cd "$(dirname "$0")/.." || exit 1

if ! command -v curl >/dev/null 2>&1; then
    printf 'test-dash-blood.sh: skipping (curl is missing)\n'
    exit 0
fi

BIN="${BERNIE_BLOOD_BIN:-${PWD}/bin/bernie-blood}"
if [ ! -x "$BIN" ]; then
    printf 'test-dash-blood.sh: missing executable %s\n' "$BIN" >&2
    exit 1
fi

# Every bernie directory lives under $HOME, never /tmp.
BASE="${RUNNER_TEMP:-${HOME}/bernie-build}/test-dash-blood"
export BERNIE_STATE_DIR="$BASE/state"
export BERNIE_CONFIG_DIR="$BASE/config"
export BERNIE_DATA_DIR="$BASE/data"
export BERNIE_CACHE_DIR="$BASE/cache"
export BERNIE_ROOT="$BASE/host"

fail() { printf '  FAIL  %s\n' "$1"; exit 1; }
pass() { printf '  PASS  %s\n' "$1"; }

cleanup() {
    "$BIN" dash stop >/dev/null 2>&1 || true
    rm -rf "$BASE"
}
trap cleanup EXIT

rm -rf "$BASE"
mkdir -p "$BERNIE_STATE_DIR" "$BERNIE_CONFIG_DIR" "$BERNIE_DATA_DIR" "$BERNIE_CACHE_DIR" "$BERNIE_ROOT"

PORT=$(python3 -c 'import socket;s=socket.socket();s.bind(("127.0.0.1",0));print(s.getsockname()[1]);s.close()' 2>/dev/null)
if [ -z "$PORT" ]; then
    PORT=$((22000 + $$ % 20000))
fi
ADDR="127.0.0.1:$PORT"
TOKEN_FILE="$BERNIE_STATE_DIR/dashboard/token"

printf 'test 1: status before the start\n'
out=$("$BIN" dash status 2>&1) || fail "status exited non-zero"
case "$out" in
    *"not running"*) pass "status says not running" ;;
    *) printf '%s\n' "$out"; fail "status does not say not running" ;;
esac

printf 'test 2: start brings the service up (embedded web UI)\n'
out=$("$BIN" dash start --listen "$ADDR" 2>&1) || { printf '%s\n' "$out"; fail "dash start exited non-zero"; }
case "$out" in
    *"?token="*) pass "the URL carries the token" ;;
    *) printf '%s\n' "$out"; fail "the URL carries no token" ;;
esac
case "$out" in
    *"ssh -L"*) pass "the ssh -L hint is printed" ;;
    *) printf '%s\n' "$out"; fail "no ssh -L hint" ;;
esac

printf 'test 3: status after the start\n'
out=$("$BIN" dash status 2>&1) || fail "status exited non-zero"
case "$out" in
    *"running"*) pass "status says running" ;;
    *) printf '%s\n' "$out"; fail "status does not say running" ;;
esac

printf 'test 4: the token file is mode 0600\n'
if [ "$(uname -s)" = "Darwin" ]; then
    mode=$(stat -f '%Sp' "$TOKEN_FILE")
else
    mode=$(stat -c '%A' "$TOKEN_FILE")
fi
case "$mode" in
    -rw-------*) pass "token file mode $mode" ;;
    *) fail "token file mode is $mode, want -rw-------" ;;
esac

TOK=$(cat "$TOKEN_FILE")

printf 'test 5: a request without the token answers 401\n'
code=$(curl -s -o /dev/null -w '%{http_code}' "http://$ADDR/")
[ "$code" = "401" ] || fail "no token: got $code, want 401"
pass "no token: 401"

printf 'test 6: the URL with ?token= answers 200 after the redirect (embedded HTML)\n'
html=$(curl -s -L -c "$BASE/cookies" -w '\n%{http_code}' "http://$ADDR/?token=$TOK")
code=$(printf '%s\n' "$html" | tail -n 1)
[ "$code" = "200" ] || fail "with token: got $code, want 200"
grep -qi '<html' <<< "$html" || fail "embedded index.html missing <html>"
pass "with token: 200 embedded HTML"

printf 'test 7: the Authorization header answers 200\n'
code=$(curl -s -o /dev/null -w '%{http_code}' -H "Authorization: Bearer $TOK" "http://$ADDR/api/hw")
[ "$code" = "200" ] || fail "bearer: got $code, want 200"
pass "bearer: 200"

printf 'test 8: a second start is refused\n'
out=$("$BIN" dash start --listen "$ADDR" 2>&1) && fail "the second start succeeded"
case "$out" in
    *"already running"*) pass "the second start is refused" ;;
    *) printf '%s\n' "$out"; fail "the second start is not refused clearly" ;;
esac

printf 'test 9: --rotate-token replaces the token\n'
"$BIN" dash stop >/dev/null 2>&1
"$BIN" dash start --listen "$ADDR" --rotate-token >/dev/null 2>&1 || fail "the start after the stop failed"
TOK2=$(cat "$TOKEN_FILE")
[ "$TOK" != "$TOK2" ] || fail "the token did not change"
code=$(curl -s -L -c "$BASE/cookies2" -o /dev/null -w '%{http_code}' "http://$ADDR/?token=$TOK2")
[ "$code" = "200" ] || fail "the new token: got $code, want 200"
pass "the token rotated"

printf 'test 10: stop ends the service\n'
out=$("$BIN" dash stop 2>&1) || fail "dash stop exited non-zero"
case "$out" in
    *"stopped"*) pass "stop says stopped" ;;
    *) printf '%s\n' "$out"; fail "stop does not say stopped" ;;
esac

printf 'test 11: status after the stop\n'
out=$("$BIN" dash status 2>&1) || fail "status exited non-zero"
case "$out" in
    *"not running"*) pass "status says not running" ;;
    *) printf '%s\n' "$out"; fail "status does not say not running" ;;
esac

printf 'test 12: a second stop is not an error\n'
"$BIN" dash stop >/dev/null 2>&1 || fail "the second stop failed"
pass "the second stop is not an error"

printf 'all blood dash tests passed\n'
