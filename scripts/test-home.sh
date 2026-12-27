#!/bin/sh
# Called by TestMCPPostgres from an isolated Home checkout.
set -eu
export NO_PROXY="localhost,127.0.0.1,::1" no_proxy="localhost,127.0.0.1,::1"
: "${SATURDAY_DEV_ORIGIN:?test server required}"
out=$(mktemp -d)
port=${HOME_E2E_PORT:-4347}
base="http://127.0.0.1:$port"
pw() {
  npx --yes --package @playwright/cli playwright-cli -s="home-$$" "$@"
}
if curl -s "$base" >/dev/null; then echo "Port $port is busy"; exit 1; fi
node_modules/.bin/astro dev --ignore-lock --host 127.0.0.1 --port "$port" >"$out/astro.log" 2>&1 &
server=$!
cleanup() {
  kill "$server" 2>/dev/null || true
  pw close >/dev/null 2>&1 || true
  rm -rf "$out"
}
trap cleanup EXIT
trap 'exit 1' INT TERM
for i in $(seq 1 60); do
  if curl -fsS "$base/saturday/v3/members" 2>/dev/null | grep -q Alex; then break; fi
  if [ "$i" = 60 ]; then tail -20 "$out/astro.log"; exit 1; fi
  sleep 1
done
cd "$out"
pw open about:blank
pw route '**/src/utils/auth.ts*' --content-type application/javascript --body='export const makeLogtoClient = () => ({isAuthenticated: async () => true, getIdTokenClaims: async () => ({roles:["Repair Member"]}), getAccessToken: async () => "home-fixture"})'
check_page() {
  pw goto "$base$1"
  for i in $(seq 1 20); do
    pw snapshot --filename snapshot.yml >/dev/null
    if grep -q "$2" snapshot.yml && grep -q "$3" snapshot.yml; then
      if grep -Eq '100000000[12]|private notes' snapshot.yml; then echo "Private value leaked"; exit 1; fi
      return
    fi
    sleep 1
  done
  tail -35 snapshot.yml
  pw console error
  exit 1
}
check_page /members Alex Kim
check_page '/repair/admin?eventid=1' 5551234 放弃
echo 'Home directory, authenticated assignment and callback passed'
