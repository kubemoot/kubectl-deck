#!/usr/bin/env bash
# Builds docs/assets/deck-demo.gif: `kubectl deck` starting, the menu, Headlamp chosen and opened in a browser, then Grafana
# chosen and its dashboard in a browser.
#
# This is a developer tool. It is never run in CI. It creates a throwaway kind cluster (deck-demo) with its own
# KUBECONFIG in a scratch folder, installs Headlamp and Grafana from their official Helm charts (Grafana with anonymous
# viewer access and one provisioned dashboard, for this demo cluster only), records the terminal with vhs, captures
# Headlamp and the Grafana dashboard with Playwright's Chromium, joins both with ffmpeg and deletes the cluster at the end,
# also when a step fails. It never touches ~/.kube/config.
#
# Needs: docker, kind, helm, kubectl, go, ffmpeg, node and npm (put node on PATH first). It downloads, with no sudo:
# vhs (go install), ttyd (a static binary, when ttyd is not on PATH) and Playwright's Chromium.
#
# With --media it builds the shorter animations and the screenshots of the docs instead, on the same cluster
# (hack/demo/media.sh, which it sources).
#
# deck never reaches the real clipboard here: fake clipboard programs come first on PATH and discard what they get.
#
# Usage: hack/demo/make-demo.sh [--media] [workdir]     (make demo, make demo-media)
set -euo pipefail

MEDIA=
if [[ ${1:-} == --media ]]; then MEDIA=1; shift; fi

# Pinned versions. Playwright is pinned by package.json and package-lock.json beside this script. For the rest, Renovate
# reads the comment above each one (renovate.json, the customManager for this file). The ttyd checksum is the sha256 of
# ttyd.x86_64 of that release (the release's SHA256SUMS lists it): update both together.
# renovate: datasource=github-releases depName=charmbracelet/vhs
VHS_VERSION=v0.10.0
# renovate: datasource=github-releases depName=tsl0922/ttyd
TTYD_VERSION=1.7.7
TTYD_SHA256=8a217c968aba172e0dbf3f34447218dc015bc4d5e59bf51db2f2cd12b7be4f55
# renovate: datasource=helm depName=headlamp registryUrl=https://kubernetes-sigs.github.io/headlamp/
HEADLAMP_CHART_VERSION=0.40.0
# renovate: datasource=helm depName=grafana registryUrl=https://grafana-community.github.io/helm-charts
GRAFANA_CHART_VERSION=15.9.0
# renovate: datasource=docker depName=kindest/node
KIND_NODE_VERSION=v1.35.0
KIND_NODE_IMAGE=kindest/node:$KIND_NODE_VERSION

CLUSTER=deck-demo
HERE=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
ROOT=$(cd "$HERE/../.." && pwd)
WORK=${1:-${TMPDIR:-/tmp}/deck-demo-work}
OUT=$ROOT/docs/assets/deck-demo.gif
mkdir -p "$WORK"/{bin,tools,xdg/config,xdg/cache,xdg/data,xdg/state,xdg/runtime}
chmod 700 "$WORK/xdg/runtime"

export KUBECONFIG=$WORK/kc
export XDG_CONFIG_HOME=$WORK/xdg/config XDG_CACHE_HOME=$WORK/xdg/cache XDG_DATA_HOME=$WORK/xdg/data
export XDG_STATE_HOME=$WORK/xdg/state XDG_RUNTIME_DIR=$WORK/xdg/runtime
unset KUBECTL_DECK_SETTINGS

watcher_pid=
cleanup() {
  [[ -n "$watcher_pid" ]] && kill "$watcher_pid" 2>/dev/null || true
  kind delete cluster --name "$CLUSTER" --kubeconfig "$KUBECONFIG" >/dev/null 2>&1 || true
}
trap cleanup EXIT

need() { command -v "$1" >/dev/null || { echo "make-demo: $1 is missing and cannot be installed without sudo; install it and run again" >&2; exit 1; }; }
for tool in docker kind helm kubectl go ffmpeg node npm; do need "$tool"; done

# --- tools, none needing sudo ---
GOBIN=$WORK/tools go install "github.com/charmbracelet/vhs@$VHS_VERSION"
if ! command -v ttyd >/dev/null; then
  curl -fsSL -o "$WORK/tools/ttyd" "https://github.com/tsl0922/ttyd/releases/download/$TTYD_VERSION/ttyd.x86_64"
  echo "$TTYD_SHA256  $WORK/tools/ttyd" | sha256sum -c - || { rm -f "$WORK/tools/ttyd"; echo "make-demo: the ttyd download does not match its pinned sha256" >&2; exit 1; }
  chmod +x "$WORK/tools/ttyd"
fi
mkdir -p "$WORK/pw"
cp "$HERE/package.json" "$HERE/package-lock.json" "$HERE/capture.mjs" "$WORK/pw/"
(cd "$WORK/pw" && npm ci --silent && npx playwright install chromium)

# --- deck, as kubectl-deck on a PATH that kubectl reads ---
# The banner shows the latest release the tags name; a clone with no release tag builds as a development build.
VERSION=$(git -C "$ROOT" tag --list 'v*' --sort=-v:refname | awk '!/-/ { sub(/^v/, ""); print; exit }')
VERSION_FLAGS=${VERSION:+-X github.com/kubemoot/kubectl-deck/internal/version.Version=$VERSION}
(cd "$ROOT" && CGO_ENABLED=0 go build -ldflags "$VERSION_FLAGS" -o "$WORK/bin/kubectl-deck" ./cmd/kubectl-deck)

# --- fake clipboard programs, first on PATH: a copy is discarded and a paste is empty (powershell.exe is what deck runs
# from WSL) ---
for name in powershell.exe wl-copy wl-paste xclip xsel pbcopy pbpaste; do
  printf '#!/bin/sh\ncat >/dev/null 2>&1 </dev/stdin || true\n' > "$WORK/bin/$name"
  chmod +x "$WORK/bin/$name"
done

# --- the cluster ---
kind delete cluster --name "$CLUSTER" --kubeconfig "$KUBECONFIG" >/dev/null 2>&1 || true
kind create cluster --name "$CLUSTER" --kubeconfig "$KUBECONFIG" --image "$KIND_NODE_IMAGE" --wait 120s
helm repo add headlamp https://kubernetes-sigs.github.io/headlamp/ --force-update >/dev/null
helm repo add grafana-community https://grafana-community.github.io/helm-charts --force-update >/dev/null
helm install headlamp headlamp/headlamp --version "$HEADLAMP_CHART_VERSION" -n headlamp --create-namespace --wait --timeout 5m
helm install grafana grafana-community/grafana --version "$GRAFANA_CHART_VERSION" -n monitoring --create-namespace \
  -f "$HERE/grafana-values.yaml" --set-file "dashboards.demo.cluster-overview.json=$HERE/dashboard.json" --wait --timeout 5m
# Grafana's login, as the tutorial sets it: Enter copies it (to the fake clipboard) and the menu shows where it is read from.
kubectl -n monitoring annotate service grafana --overwrite \
  deck.kubemoot.org/credential=secret:grafana/admin-password deck.kubemoot.org/user=admin
kubectl -n headlamp create token headlamp --duration 1h > "$WORK/token"
# Startup probe failures leave Warning events that Headlamp's overview would show: the demo starts from a settled cluster.
kubectl delete events --all --all-namespaces >/dev/null

# --- a BROWSER that records the addresses, one line each, and starts nothing ---
cat > "$WORK/bin/record-browser" <<SH
#!/bin/sh
printf '%s\n' "\$1" >> "$WORK/urls"
SH
chmod +x "$WORK/bin/record-browser"
export BROWSER=$WORK/bin/record-browser
# A terminal that takes color, and the built deck first on PATH.
unset NO_COLOR REDUCE_MOTION
export TERM=xterm-256color COLORTERM=truecolor
export PATH=$WORK/bin:$WORK/tools:$PATH

if [[ -n "$MEDIA" ]]; then
  # shellcheck source=hack/demo/media.sh
  source "$HERE/media.sh"
  exit 0
fi
rm -f "$WORK/urls" "$WORK/headlamp.png" "$WORK/grafana.png"

# nth_url waits until deck has opened the nth address, and prints it to a file.
nth_url() {
  # A safety net, not flow control: the loop ends when deck has opened the address.
  for _ in $(seq 1 600); do [[ -f $WORK/urls && $(wc -l < "$WORK/urls") -ge $1 ]] && break; sleep 0.2; done
  [[ -f $WORK/urls && $(wc -l < "$WORK/urls") -ge $1 ]] || return 1
  sed -n "${1}p" "$WORK/urls" > "$WORK/url$1"
}

# --- capture each page as soon as deck opens it, while its forward is up ---
(
  nth_url 1 || exit 1
  sleep 3
  (cd "$WORK/pw" && node capture.mjs headlamp "$WORK/url1" "$WORK/token" "$WORK/headlamp.png")
  nth_url 2 || exit 1
  sleep 2
  (cd "$WORK/pw" && node capture.mjs grafana "$WORK/url2" "$WORK/grafana.png")
) &
watcher_pid=$!

# --- record the terminal ---
(cd "$WORK" && vhs "$HERE/deck-demo.tape")
wait "$watcher_pid"; watcher_pid=
for shot in headlamp grafana; do
  [[ -s $WORK/$shot.png ]] || { echo "make-demo: no $shot screenshot was taken" >&2; exit 1; }
done

# --- join: terminal part one, a crossfade, Headlamp, a crossfade, terminal part two, a crossfade, Grafana, and the loop ---
# PART_ONE_SECONDS is where deck-demo.tape ends part one (the frames before its first Hide wait); keep them together.
W=1000
H=428
BG=0x1a1b26
PART_ONE_SECONDS=${PART_ONE_SECONDS:-9.1}
FIT="scale=$W:$H:force_original_aspect_ratio=decrease:flags=lanczos,pad=$W:$H:(ow-iw)/2:(oh-ih)/2:color=$BG,fps=8,format=yuv420p"
FADE=0.4
HOLD=2.2
TERM_LEN=$(ffprobe -v error -show_entries format=duration -of csv=p=0 "$WORK/demo-terminal.mp4")
read -r STILL1 OFF1 OFF2 OFF3 < <(awk -v t="$TERM_LEN" -v a="$PART_ONE_SECONDS" -v f="$FADE" -v h="$HOLD" 'BEGIN{
  b = t - a; s1 = h + 2*f; o1 = a - f; o2 = o1 + s1 - f; o3 = o2 + b - f
  printf "%.2f %.2f %.2f %.2f\n", s1, o1, o2, o3 }')
STILL2=$(awk -v h="$HOLD" -v f="$FADE" 'BEGIN{print h+f}')
ffmpeg -y -v error -i "$WORK/demo-terminal.mp4" -loop 1 -t "$STILL1" -i "$WORK/headlamp.png" -loop 1 -t "$STILL2" -i "$WORK/grafana.png" \
  -filter_complex "[0:v]trim=0:${PART_ONE_SECONDS},setpts=PTS-STARTPTS,${FIT}[a];[0:v]trim=${PART_ONE_SECONDS},setpts=PTS-STARTPTS,${FIT}[c];[1:v]${FIT}[b];[2:v]${FIT}[d];[a][b]xfade=transition=fade:duration=$FADE:offset=${OFF1}[ab];[ab][c]xfade=transition=fade:duration=$FADE:offset=${OFF2}[abc];[abc][d]xfade=transition=fade:duration=$FADE:offset=${OFF3},split[s0][s1];[s0]palettegen=max_colors=160:stats_mode=diff[p];[s1][p]paletteuse=dither=none:diff_mode=rectangle" \
  -loop 0 "$OUT"
ls -l "$OUT"
