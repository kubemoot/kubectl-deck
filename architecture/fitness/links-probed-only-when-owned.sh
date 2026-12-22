#!/usr/bin/env bash
# Rule: links-probed-only-when-owned
# ADL: ASSERT [links-probed-only-when-owned] the link check sends a request only to entries from the person's own settings file or to loopback addresses, unless checkLinks is all: every caller of the probe function asks the controller's probes first, and probes reads the checkLinks setting, the entry's file source and the loopback test
# Generated from adl/ by prompts/generate-fitness.md. Regenerate; never hand-edit.
# Engine: arch_read_go_code and arch_read_go_functions (the lines of the shipped Go sources, with their function), judged with grep, awk and sed.
set -uo pipefail
# shellcheck source-path=SCRIPTDIR source=lib/lib.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib/lib.sh"
arch_init links-probed-only-when-owned "${1:-}"
code="$(arch_read_go_code)" || { arch_fail "no Go source found, so nothing can be checked"; arch_done; }
funcs="$(arch_read_go_functions)" || { arch_fail "no Go source found, so nothing can be checked"; arch_done; }

controller_re="$(arch_path_re controller-package)"
pagecheck_re="$(arch_path_re pagecheck-package)"
forward_re="$(arch_path_re forward-checker)"
probe_names="$(arch_define probe-functions)"
loopback_only="$(arch_define loopback-only-probes)"
loopback_test="$(arch_define loopback-test)"
ownership="$(arch_define ownership-evidence)"
checker_re="$(arch_path_re route-checker)"
book_re="$(arch_path_re route-book)"
public_probe="$(arch_define public-probe)"
probe_rule="$(arch_define route-probe-rule)"

report() { # case, what: one failure per evidence line on stdin
  local line
  while IFS= read -r line; do
    [ -n "${line}" ] && arch_fail "$1" "${line}: $2"
  done
}

# body_of <function name> <path regex>: the lines of the named function in the matching files, from the function reader
body_of() { grep -E "^[^:]+:[0-9]+:\[$1\] " <<<"${funcs}" | arch_in "$2" || true; }

# send_names: the names of the pagecheck functions that send a request, itself or through a function that does
send_names() {
  local pc names senders="" next
  pc="$(arch_in "${pagecheck_re}" <<<"${funcs}")"
  names="$(sed -nE 's/^[^:]+:[0-9]+:\[([^]]+)\].*/\1/p' <<<"${pc}" | sort -u)"
  next="$(grep -E '\.Do\(|http\.(Get|Head|Post|NewRequest)' <<<"${pc}" | sed -nE 's/^[^:]+:[0-9]+:\[([^]]+)\].*/\1/p' | sort -u)"
  while [ "${next}" != "${senders}" ]; do
    senders="${next}"
    local re
    re="\\b($(tr '\n' '|' <<<"${senders}" | sed 's/|$//'))\\("
    next="$( { printf '%s\n' "${senders}"; while IFS= read -r n; do
      [ -n "$(grep -E "^[^:]+:[0-9]+:\[${n}\] .*${re}" <<<"${pc}" || true)" ] && printf '%s\n' "${n}"
    done <<<"${names}"; } | sort -u | grep -v '^$' || true)"
  done
  printf '%s\n' "${senders}"
}

# probe-outside-the-controller, narrowed by the allowance loopback-only-probes-may-be-asked-by-the-forward-checker
outside="$(arch_out "${controller_re}" <<<"${code}" | arch_out "${pagecheck_re}")"
outside_not_forward="$(arch_out "${forward_re}" <<<"${outside}")"
for p in ${probe_names}; do
  if [[ " ${loopback_only} " == *" ${p} "* ]]; then
    grep -E "\\.${p}\\([^)]" <<<"${outside_not_forward}" |
      report probe-outside-the-controller "calls ${p} outside the controller and pagecheck packages"
  else
    grep -E "\\.${p}\\b" <<<"${outside}" |
      report probe-outside-the-controller "refers to ${p} outside the controller and pagecheck packages"
  fi
done
for n in $(send_names); do
  [[ " ${probe_names} " == *" ${n} "* ]] && continue
  [[ "${n}" =~ ^[A-Z] ]] || continue
  grep -E "pagecheck\\.${n}\\b|\\.${n}\\([^)]" <<<"${outside}" |
    report probe-outside-the-controller "uses ${n}, which sends a request, outside the controller and pagecheck packages"
done

# loopback-probe-skips-the-loopback-test
status_body="$(body_of Status "${pagecheck_re}")"
if [ -z "$(grep -E "\\b${loopback_test}\\(" <<<"${status_body}" || true)" ]; then
  arch_fail loopback-probe-skips-the-loopback-test "Status in the pagecheck package does not call ${loopback_test}"
fi

# probe-without-asking
alt="${probe_names// /|}"
held="$(grep -oE "[A-Za-z_]+[[:space:]]*(:=|=|:)[[:space:]]*pagecheck\\.(${alt})\\b" <<<"${code}" | sed -E 's/[[:space:]]*(:=|=|:).*//' | sort -u)"
held_re="pagecheck\\.(${alt})\\b"
for h in ${held}; do held_re="${held_re}|\\b${h}\\("; done
users="$(grep -E "${held_re}" <<<"$(arch_in "${controller_re}" <<<"${funcs}")" | sed -nE 's/^[^:]+:[0-9]+:\[([^]]+)\].*/\1/p' | sort -u)"
for u in ${users}; do
  [ "${u}" = "probes" ] && continue
  if [ -z "$(grep -E "^[^:]+:[0-9]+:\\[${u}\\] .*\\bprobes\\(" <<<"$(arch_in "${controller_re}" <<<"${funcs}")" || true)" ]; then
    arch_fail probe-without-asking "controller function ${u} uses a probe without calling probes"
  fi
done

# probes-skips-the-ownership-check
probes_body="$(body_of probes "${controller_re}")"
for name in ${ownership}; do
  if [ -z "$(grep -E "\\b${name}\\b" <<<"${probes_body}" || true)" ]; then
    arch_fail probes-skips-the-ownership-check "probes does not use ${name}"
  fi
done

# public-probe-outside-the-route-checker, narrowed by the allowance route-checker-may-call-the-public-probe
# (the route checker file may call it; a func line that declares it is not a reference)
arch_out "${checker_re}" <<<"${code}" | grep -E "\\b${public_probe}\\b" | grep -vE ':[0-9]+:func ' |
  report public-probe-outside-the-route-checker "refers to ${public_probe} outside the route checker file"

# route-book-probes-without-the-rule
book_calls="$(arch_in "${book_re}" <<<"${code}" | grep -E '\.Check\(' || true)"
book_bad="$(grep -vE "\\b${probe_rule} != nil && [A-Za-z_.]*\\.?${probe_rule}\\(" <<<"${book_calls}" || true)"
report route-book-probes-without-the-rule "calls the checker without testing the job's ${probe_rule} rule" <<<"${book_bad}"
arch_done
