# Records assets/settings.png and assets/models.png with VHS. Run it the same
# way as demo.tape. Both screenshots are then cropped to their content:
#
#   ffmpeg -i settings.png -vf "crop=1600:640:0:0,scale=1200:-1" assets/settings.png
#   ffmpeg -i models.png   -vf "crop=1600:360:0:0,scale=1200:-1" assets/models.png

Output screenshots.gif
Require seek

Set Shell "bash"
Set FontSize 24
Set Width 1600
Set Height 1000
Set Padding 36
Set Theme { "name": "hanga", "background": "#151311", "foreground": "#ece3cf", "cursor": "#e66a4a", "selection": "#38332c", "black": "#151311", "red": "#e66a4a", "green": "#9db27c", "yellow": "#dcae62", "blue": "#7f9fc4", "magenta": "#c49bb4", "cyan": "#8fb8b0", "white": "#ece3cf", "brightBlack": "#8f877a", "brightRed": "#e77c5e", "brightGreen": "#9db27c", "brightYellow": "#dcae62", "brightBlue": "#7f9fc4", "brightMagenta": "#c49bb4", "brightCyan": "#8fb8b0", "brightWhite": "#ffffff" }

Env HOME "/tmp/seek-demo"

Type "seek"
Enter
Sleep 2s

Type "/settings"
Sleep 300ms
Enter
Sleep 1s
Down 7
Sleep 800ms
Screenshot settings.png
Escape
Sleep 800ms

# The model list loads from the provider; give it time.
Type "/model "
Sleep 5s
Type "gemma"
Sleep 2s
Screenshot models.png
Ctrl+C
Sleep 500ms
