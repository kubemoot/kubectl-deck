# The terminal half of docs/assets/deck-demo.gif. hack/demo/make-demo.sh runs this with vhs, after it sets the
# environment: KUBECONFIG, XDG folders and BROWSER all point at a throwaway kind cluster and scratch folders.
#
# The recording has two parts that make-demo.sh joins around two browser captures: part one ends with Headlamp opened,
# part two shows Grafana chosen and opened. Frames are recorded only while the tape shows, so the Hide blocks leave the
# waits for the captures out. make-demo.sh cuts at PART_ONE_SECONDS; change both together.
Output "demo-terminal.mp4"
Set Shell "bash"
Set FontSize 17
Set Width 1500
Set Height 640
Set Padding 14
Set Theme "TokyoNight"
Set TypingSpeed 70ms

# A terminal that takes color: deck reads TERM, COLORTERM and NO_COLOR like any program does.
Env TERM "xterm-256color"
Env COLORTERM "truecolor"

Hide
Type "unset NO_COLOR REDUCE_MOTION && export PS1='$ ' && clear"
Enter
Sleep 500ms
Show

Sleep 700ms
Type "kubectl deck"
Sleep 500ms
Enter
Sleep 2500ms

# The menu is up. Look at the next entry, then come back to Headlamp and open it.
Down 1
Sleep 1200ms
Up 1
Sleep 1000ms
Enter
Sleep 1200ms

# deck offers to use the headlamp service account for the login.
Type "y"
Sleep 1800ms

# End of part one. The script captures Headlamp in the browser while deck keeps the forward up.
Hide
Sleep 25s
Show

# Part two: back in the terminal, choose Grafana and open it.
Sleep 600ms
Down 1
Sleep 1200ms
Enter
Sleep 2200ms

# End of part two. The script captures the Grafana dashboard, then the session ends.
Hide
Sleep 25s
