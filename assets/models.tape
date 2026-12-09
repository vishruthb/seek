# Records the providers clip for the website (landing/public/media): the
# /model list filtered as you type, with prices. Sized like site.tape. Run
# it the same way as demo.tape, then encode it as site.tape says, with
# models in place of session.

Output models.mp4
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
Type "/model "
# The model list loads from the provider.
Sleep 4s
Type@140ms "gemma"
Sleep 1200ms
Screenshot poster.png
Down
Sleep 700ms
Down
Sleep 700ms
Down
Sleep 1500ms
Escape
Sleep 400ms
Ctrl+C
Sleep 400ms
