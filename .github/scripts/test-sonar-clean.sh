#!/usr/bin/env bash
# Tests sonar-clean.sh against a fake curl that answers each API path from a file.
# Usage: bash .github/scripts/test-sonar-clean.sh   (exit 0 = all passed)
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
script="${here}/sonar-clean.sh"
failures=0
check() { if [ "$2" = "$3" ]; then echo "ok   $1"; else echo "FAIL $1: want [$2] got [$3]"; failures=$((failures + 1)); fi; }

work="$(mktemp -d)"; trap 'rm -rf "$work"' EXIT
mkdir -p "${work}/bin"
# The fake serves gate.json, issues.json or hotspots.json by the API path in its last argument,
# and records its arguments and standard input so the test can see where the token went.
cat > "${work}/bin/curl" <<EOF2
#!/usr/bin/env bash
printf '%s\n' "\$@" >> "${work}/argv"
cat >> "${work}/stdin"
url="\${!#}"
case "\$url" in
  */qualitygates/*) f=gate ;;
  */issues/*) f=issues ;;
  */measures/*) f=hotspots ;;
  *) exit 22 ;;
esac
[ -f "${work}/\${f}.json" ] || exit 22
cat "${work}/\${f}.json"
EOF2
chmod +x "${work}/bin/curl"

answers() {
  printf '{"projectStatus":{"status":"%s"}}' "$1" > "${work}/gate.json"
  printf '{"total":%s,"paging":{"total":%s}}' "$2" "$2" > "${work}/issues.json"
  printf '{"component":{"measures":[{"metric":"security_hotspots","value":"%s"}]}}' "$3" > "${work}/hotspots.json"
}
run() { PATH="${work}/bin:${PATH}" SONAR_HOST_URL=https://sonar.example SONAR_TOKEN=sekrit-token bash "$script" "${1:-kubectl-deck}" >"${work}/out" 2>&1 && echo 0 || echo $?; }

answers OK 0 0
check "a passed gate with nothing open is clean" 0 "$(run)"
check "the summary line names the counts" 1 "$(grep -c 'gate OK, 0 open issues, 0 hotspots' "${work}/out")"
check "the token never reaches argv" 0 "$(grep -c 'sekrit-token' "${work}/argv" || true)"
check "the token goes in the header on stdin" 1 "$(grep -c -m1 'Authorization: Bearer sekrit-token' "${work}/stdin")"
answers ERROR 0 0
check "a failed gate refuses" 1 "$(run)"
answers OK 3 0
check "an open issue refuses" 1 "$(run)"
answers OK 0 2
check "a hotspot to review refuses" 1 "$(run)"
rm -f "${work}/hotspots.json"
check "an unreadable API fails closed" 2 "$(run)"
answers OK 0 0
printf 'not json' > "${work}/issues.json"
check "an unparsable answer fails closed" 2 "$(run)"
answers OK 0 0
printf '{"component":{"measures":[]}}' > "${work}/hotspots.json"
check "an answer with no count fails closed" 2 "$(run)"
check "a bad project key is refused" 64 "$(run 'bad key')"
check "a missing token is refused" 64 "$(PATH="${work}/bin:${PATH}" SONAR_HOST_URL=https://sonar.example bash "$script" kubectl-deck >/dev/null 2>&1 && echo 0 || echo $?)"

if [ "$failures" -ne 0 ]; then
  echo "${failures} failed"
  exit 1
fi
echo "all passed"
