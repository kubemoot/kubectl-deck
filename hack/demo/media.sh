# shellcheck shell=bash
# The shorter animations and the screenshots of the docs. make-demo.sh --media sources this once its cluster is up, with
# the tools, the fake clipboard and the throwaway folders in place (HERE, ROOT, WORK, KUBECONFIG, XDG_*).

ASSETS=$ROOT/docs/assets
CONTEXT=kind-$CLUSTER
SETTINGS=$XDG_CONFIG_HOME/kubectl-deck/settings.json

# An app of one's own beside the two charts, and a login for Grafana, as the tutorial does.
kubectl apply -f "$ROOT/examples/tutorial/hello.yaml"
kubectl rollout status deployment/hello --timeout=180s
kubectl -n monitoring annotate service grafana --overwrite \
  deck.kubemoot.org/credential=secret:grafana/admin-password deck.kubemoot.org/user=admin

# record NAME TAPE: runs the tape in an empty folder, where its files land.
record() {
  rm -rf "${WORK:?}/$1" "$XDG_STATE_HOME/kubectl-deck" "$XDG_RUNTIME_DIR/kubectl-deck"
  mkdir -p "$WORK/$1"
  (cd "$WORK/$1" && vhs "$HERE/$2")
}

# gif VIDEO OUT: a looping GIF 1000 pixels wide, in the colors of the video.
gif() {
  ffmpeg -y -v error -i "$1" \
    -filter_complex "fps=8,scale=1000:-1:flags=lanczos,split[s0][s1];[s0]palettegen=max_colors=128:stats_mode=diff[p];[s1][p]paletteuse=dither=none:diff_mode=rectangle" \
    -loop 0 "$2"
}

# still IN OUT [FILTER]: the screenshot with its colors in a palette, which keeps the file small.
still() {
  ffmpeg -y -v error -i "$1" -filter_complex "${3:-null},split[s0][s1];[s0]palettegen=max_colors=64[p];[s1][p]paletteuse=dither=none" "$2"
}

record ci deck-ci.tape
gif "$WORK/ci/ci.mp4" "$ASSETS/deck-ci.gif"

record shots deck-shots.tape
# The menu has no status line to show: the empty rows under it are cut off.
still "$WORK/shots/menu.png" "$ASSETS/deck-menu.png" crop=iw:920:0:0
still "$WORK/shots/forwards.png" "$ASSETS/deck-forwards.png"

mkdir -p "$(dirname "$SETTINGS")"
printf '{ "contexts": { "%s": { "production": true } } }\n' "$CONTEXT" > "$SETTINGS"
chmod 600 "$SETTINGS"
record production deck-production.tape
gif "$WORK/production/production.mp4" "$ASSETS/deck-production.gif"
rm -f "$SETTINGS"

# The settings page, on a settings file made for the picture.
PAGE=$WORK/settings-page.json
cp "$HERE/settings-page.json" "$PAGE"
chmod 600 "$PAGE"
kubectl-deck settings --context "$CONTEXT" --settings "$PAGE" --no-browser > "$WORK/settings.log" 2>&1 &
settings_pid=$!
# A safety net, not flow control: the loop ends when deck has printed the address.
for _ in $(seq 1 300); do
  grep -om1 'http://127\.0\.0\.1:[^ ]*' "$WORK/settings.log" > "$WORK/settings.url" && break
  kill -0 "$settings_pid" 2>/dev/null || break
  sleep 0.2
done
[[ -s $WORK/settings.url ]] || { cat "$WORK/settings.log" >&2; echo "make-demo: deck printed no settings address" >&2; exit 1; }
(cd "$WORK/pw" && node capture.mjs settings "$WORK/settings.url" "$WORK/settings.png")
still "$WORK/settings.png" "$ASSETS/deck-settings.png"
kill "$settings_pid" 2>/dev/null || true
wait "$settings_pid" 2>/dev/null || true

ls -l "$ASSETS"
