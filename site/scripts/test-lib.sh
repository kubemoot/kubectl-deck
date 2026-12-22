#!/usr/bin/env bash
# Sourced by the site script tests: expect_status NAME WANT CMD... runs the command with its
# output kept, compares the exit status, and counts failures; finish exits 1 when any
# expectation failed.

failures=0

expect_status() {
  local name="$1" want="$2" got=0 out
  shift 2
  out="$("$@" 2>&1)" || got=$?
  if ((got != want)); then
    echo "FAIL ${name}: exit ${got}, want ${want}"
    printf '  %s\n' "${out//$'\n'/$'\n  '}"
    failures=$((failures + 1))
  else
    echo "ok   ${name}"
  fi
}

finish() {
  if ((failures > 0)); then
    echo "${failures} test(s) failed" >&2
    exit 1
  fi
}
