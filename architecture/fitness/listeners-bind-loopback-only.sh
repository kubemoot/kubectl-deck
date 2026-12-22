#!/usr/bin/env bash
# Rule: listeners-bind-loopback-only
# ADL: NEVER [listeners-bind-loopback-only] a listener binds a non-loopback address: only the loopback package opens one, no source names a wildcard address, and the forwarder listens on the loopback hosts
# Generated from adl/ by prompts/generate-fitness.md. Regenerate; never hand-edit.
# Engine: arch_read_go_code (the lines of the shipped Go sources), judged with grep and awk.
set -uo pipefail
# shellcheck source-path=SCRIPTDIR source=lib/lib.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib/lib.sh"
arch_init listeners-bind-loopback-only "${1:-}"
code="$(arch_read_go_code)" || { arch_fail "no Go source found, so nothing can be checked"; arch_done; }

report() { # case, what: one failure per evidence line on stdin
  local line
  while IFS= read -r line; do
    [ -n "${line}" ] && arch_fail "$1" "${line}: $2"
  done
}

# Splits ./path:line:text, finds the receivers of listen calls and sorts them: a receiver that is an alias of net, tls
# or http in the same file is the aliased case; any other receiver but loopback is the plain case.
find_listens() {
  awk '
    { i = index($0, ":"); path = substr($0, 1, i - 1); rest = substr($0, i + 1)
      j = index(rest, ":"); loc = path ":" substr(rest, 1, j - 1); text = substr(rest, j + 1) }
    path != seen { seen = path; delete alias }
    match(text, /^[ \t]*(import[ \t]+)?[A-Za-z_][A-Za-z0-9_]*[ \t]+"(net|crypto\/tls|net\/http)"[ \t]*$/) {
      t = text; sub(/^[ \t]*(import[ \t]+)?/, "", t); sub(/[ \t].*$/, "", t)
      if (t != "_" && t != "net" && t != "tls" && t != "http") alias[t] = 1
    }
    {
      t = text
      while (match(t, /[A-Za-z_][A-Za-z0-9_]*\.Listen(AndServeTLS|AndServe|Config|TCP|UDP|Unix|IP|Packet|MulticastUDP)?[^A-Za-z0-9_]/)) {
        m = substr(t, RSTART, RLENGTH); recv = m; sub(/\..*$/, "", recv)
        if (recv in alias) print "alias\t" loc ": " m
        else if (recv != "loopback") print "plain\t" loc ": " m
        t = substr(t, RSTART + RLENGTH)
      }
    }'
}

# Prints the wildcard addresses of the rule as one regular expression for string contents.
wildcard_re() {
  local w out=""
  for w in $(arch_define wildcard-addresses); do
    case "${w}" in
      *[.\[]*) w="${w//./\\.}"; w="${w//[/\\[}"; w="${w//]/\\]}" ;;
      *) w="^${w}\$" ;;
    esac
    out="${out:+${out}|}${w}"
  done
  printf '%s\n' "${out}"
}

# Prints every string literal on the evidence lines as path:line: content, one per literal.
string_literals() {
  awk '
    { i = index($0, ":"); path = substr($0, 1, i - 1); rest = substr($0, i + 1)
      j = index(rest, ":"); loc = path ":" substr(rest, 1, j - 1); t = substr(rest, j + 1)
      while (match(t, /"[^"]*"|`[^`]*`/)) {
        print loc ": " substr(t, RSTART + 1, RLENGTH - 2)
        t = substr(t, RSTART + RLENGTH)
      }
    }'
}

# Prints the strings that name an address other than a loopback one: another IPv4 or IPv6 address, or an empty host
# with a port.
foreign_addresses() {
  awk '
    { i = index($0, ": "); loc = substr($0, 1, i - 1); s = substr($0, i + 2); t = s
      while (match(t, /[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+/)) {
        if (substr(t, RSTART, RLENGTH) != "127.0.0.1") print loc ": " s
        t = substr(t, RSTART + RLENGTH)
      }
      t = s
      while (match(t, /[0-9A-Fa-f]*:[0-9A-Fa-f:]*:[0-9A-Fa-f:]*/)) {
        if (substr(t, RSTART, RLENGTH) != "::1") print loc ": " s
        t = substr(t, RSTART + RLENGTH)
      }
      if (s ~ /^:([0-9]+|%[dsv])$/) print loc ": " s
    }'
}

outside="$(arch_out "$(arch_path_re loopback-package)" <<<"${code}")"
inside="$(arch_in "$(arch_path_re loopback-package)" <<<"${code}")"

# listens-outside-the-loopback-package, listens-through-an-aliased-import
listens="$(find_listens <<<"${outside}")"
awk -F'\t' '$1 == "plain" { print $2 }' <<<"${listens}" | report listens-outside-the-loopback-package "opens a listener or uses a listen setting"
awk -F'\t' '$1 == "alias" { print $2 }' <<<"${listens}" | report listens-through-an-aliased-import "opens a listener through an aliased import"

# names-a-wildcard-address
string_literals <<<"${outside}" \
  | WILD_RE="$(wildcard_re)" awk '{ i = index($0, ": "); if (substr($0, i + 2) ~ ENVIRON["WILD_RE"]) print }' \
  | report names-a-wildcard-address "names a wildcard address as a string"

# forwarder-skips-the-loopback-hosts
forward="$(arch_in "$(arch_path_re forward-file)" <<<"${code}")"
if [ -z "${forward}" ]; then
  arch_fail forwarder-skips-the-loopback-hosts "the forward file is missing"
else
  # the forward call (New or NewOnAddresses...) is read until its parentheses balance, so a call over several lines is judged whole
  awk '
    { i = index($0, ":"); rest = substr($0, i + 1); j = index(rest, ":"); text = substr(rest, j + 1) }
    !open && match(text, /portforward\.New(OnAddresses[A-Za-z]*)?\(/) { open = 1; depth = 0; call = ""; found = 1; start = substr($0, 1, i + j - 1) }
    open { call = call " " text; n = gsub(/\(/, "(", text); depth += n - gsub(/\)/, ")", text)
      if (depth <= 0) { open = 0; if (call !~ /loopback\.(Hosts|HostV4|HostV6)/) print start ": the forward call does not pass the loopback hosts" } }
    END { if (!found) print "no forward call found in the forward file" }' <<<"${forward}" \
    | while IFS= read -r line; do arch_fail forwarder-skips-the-loopback-hosts "${line}"; done
fi

# loopback-names-another-address
if [ -z "${inside}" ]; then
  arch_fail loopback-names-another-address "the loopback package has no source"
else
  literals="$(string_literals <<<"${inside}")"
  foreign_addresses <<<"${literals}" | report loopback-names-another-address "names an address that is not a loopback address"
  grep -E 'JoinHostPort\(""' <<<"${inside}" | report loopback-names-another-address "builds an address with an empty host"
  for a in $(arch_define loopback-addresses); do
    [ "$(grep -cF ": ${a}" <<<"${literals}")" -gt 0 ] || arch_fail loopback-names-another-address "the loopback package no longer names ${a}"
  done
fi
arch_done
