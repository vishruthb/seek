# Records the pipe clip for the website (landing/public/media): a Go panic
# piped into Seek, and its answer. Sized like site.tape. Run it the same
# way as demo.tape, from a Go project whose main panics (with no web
# framework in go.mod, so the search stays on the panic), then encode it as
# site.tape says, with pipe in place of session.

Output pipe.mp4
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

Type "go run . 2>&1 | seek"
Sleep 400ms
Enter
# go builds the program and the model thinks; the middle of that happens
# off camera. Raise these if the answer was cut off.
Sleep 6s
Hide
Sleep 18s
Show
Sleep 5s
Screenshot poster.png
Sleep 2s
