# Records the context clip for the website (landing/public/media): file
# suggestions after @[, and the detected stack. Sized like site.tape. Run
# it the same way as demo.tape, from a demo project with an
# internal/api/router.go, then encode it as site.tape says, with attach in
# place of session.

Output attach.mp4
Require seek

Set Shell "bash"
Set FontSize 26
Set LineHeight 1.5
Set Width 1312
Set Height 600
Set Padding 32
Set Framerate 30
Set TypingSpeed 40ms
Set Theme { "name": "hanga", "background": "#151311", "foreground": "#ece3cf", "cursor": "#e66a4a", "selection": "#38332c", "black": "#151311", "red": "#e66a4a", "green": "#9db27c", "yellow": "#dcae62", "blue": "#7f9fc4", "magenta": "#c49bb4", "cyan": "#8fb8b0", "white": "#ece3cf", "brightBlack": "#8f877a", "brightRed": "#e77c5e", "brightGreen": "#9db27c", "brightYellow": "#dcae62", "brightBlue": "#7f9fc4", "brightMagenta": "#c49bb4", "brightCyan": "#8fb8b0", "brightWhite": "#ffffff" }

Env HOME "/tmp/seek-demo"

Type "seek"
Enter
Sleep 1500ms
Type@90ms "explain @[ro"
Sleep 1500ms
Down
Sleep 700ms
Up
Sleep 700ms
Tab
Sleep 800ms
Screenshot poster.png
Type@45ms "and why its middleware runs twice"
Sleep 2500ms
Escape
Sleep 400ms
Ctrl+C
Sleep 400ms
