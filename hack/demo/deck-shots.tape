# The terminal screenshots of the docs, at twice the size: docs/assets/deck-menu.png and deck-forwards.png.
# hack/demo/media.sh runs this with vhs. The rows of the menu are Headlamp, Hello and Grafana, in that order.
Output "shots.mp4"
Set Shell "bash"
Set FontSize 30
Set Width 2400
Set Height 990
Set Padding 28
Set Theme "TokyoNight"
Env TERM "xterm-256color"
Env COLORTERM "truecolor"

Hide
Type "unset NO_COLOR REDUCE_MOTION && export PS1='$ ' && clear"
Enter
Sleep 500ms
# Frames must be recorded for vhs to write the video it is asked for.
Show
Type "kubectl deck"
Enter
Wait+Screen@120s /Grafana/
Down 2
# The details pane fills in the pods behind the entry.
Wait+Screen@60s /probe failures/
Sleep 1s
Screenshot "menu.png"
Up 1

# Forward Hello (the row above) and Grafana, then open the panel of live forwards.
Enter
Wait+Screen@120s /answering/
Down 1
Enter
Wait+Screen@120s /answering/
Sleep 2s
Type "f"
Wait+Screen@30s /this terminal/
Sleep 1s
Screenshot "forwards.png"
Escape
Type "q"
Sleep 1s
