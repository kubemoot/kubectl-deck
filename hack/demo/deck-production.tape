# docs/assets/deck-production.gif: a context marked as production. hack/demo/media.sh writes that settings file and runs
# this with vhs. The rows of the menu are Headlamp, Hello and Grafana, in that order.
Output "production.mp4"
Set Shell "bash"
Set FontSize 17
Set Width 1500
Set Height 560
Set Padding 14
Set Theme "TokyoNight"
Set TypingSpeed 70ms
Env TERM "xterm-256color"
Env COLORTERM "truecolor"

Hide
Type "unset NO_COLOR REDUCE_MOTION && export PS1='$ ' && clear"
Enter
Sleep 500ms
Type "kubectl deck"
Enter
Wait+Screen@120s /PRODUCTION[\s\S]*Grafana/
Sleep 1500ms
Show

Sleep 1500ms
Down 2
Sleep 1500ms
# Enter finds no public route and says why.
Enter
Wait+Screen@60s /public route/
Sleep 4000ms
# p asks for the port-forward; no login is copied.
Type "p"
Wait+Screen@120s /answering/
Sleep 4000ms
Hide
Type "q"
Sleep 1s
