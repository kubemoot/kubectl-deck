# docs/assets/deck-ci.gif: `kubectl deck up` as a script or a CI job uses it. hack/demo/media.sh runs this with vhs.
Output "ci.mp4"
Set Shell "bash"
Set FontSize 20
Set Width 1300
Set Height 380
Set Padding 16
# TokyoNight's background with a brighter foreground, so plain command output reads well.
Set Theme { "name": "deck-ci", "background": "#1a1b26", "foreground": "#c0caf5", "cursor": "#c0caf5", "black": "#15161e", "red": "#f7768e", "green": "#9ece6a", "yellow": "#e0af68", "blue": "#7aa2f7", "magenta": "#bb9af7", "cyan": "#7dcfff", "white": "#a9b1d6", "brightBlack": "#414868", "brightRed": "#f7768e", "brightGreen": "#9ece6a", "brightYellow": "#e0af68", "brightBlue": "#7aa2f7", "brightMagenta": "#bb9af7", "brightCyan": "#7dcfff", "brightWhite": "#c0caf5" }
Set TypingSpeed 30ms
Env TERM "xterm-256color"
Env COLORTERM "truecolor"

Hide
Type "unset NO_COLOR REDUCE_MOTION && export PS1='$ ' && clear"
Enter
Sleep 500ms
Show

Type `kubectl deck up grafana --context kind-deck-demo -- sh -c 'curl -s -o /dev/null -w "%{http_code}\n" "$DECK_GRAFANA_URL"'`
Sleep 600ms
Enter
# The wait ends when the command has printed the status.
Wait+Screen@120s /\n200/
Sleep 2200ms

Type "kubectl deck up grafana --context kind-deck-demo -o env"
Sleep 400ms
Enter
Wait+Screen@120s /# ready/
Sleep 3000ms
Ctrl+C
Sleep 800ms
