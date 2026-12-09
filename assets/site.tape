# Records the session video on the website (landing/public/media) with VHS.
# Sized at twice the 80-column window it plays in, so it stays sharp on
# high-density screens. Run it the same way as demo.tape, then encode:
#
#   ffmpeg -i session.mp4 -an -c:v libx264 -crf 26 -preset slow -pix_fmt yuv420p -movflags +faststart landing/public/media/session.mp4
#   ffmpeg -i session.mp4 -an -c:v libvpx-vp9 -crf 38 -b:v 0 landing/public/media/session.webm
#   cp poster.png landing/public/media/session.png

Output session.mp4
Require seek

Set Shell "bash"
Set FontSize 26
Set LineHeight 1.5
Set Width 1312
Set Height 920
Set Padding 32
Set Framerate 30
Set TypingSpeed 40ms
Set Theme { "name": "hanga", "background": "#151311", "foreground": "#ece3cf", "cursor": "#e66a4a", "selection": "#38332c", "black": "#151311", "red": "#e66a4a", "green": "#9db27c", "yellow": "#dcae62", "blue": "#7f9fc4", "magenta": "#c49bb4", "cyan": "#8fb8b0", "white": "#ece3cf", "brightBlack": "#8f877a", "brightRed": "#e77c5e", "brightGreen": "#9db27c", "brightYellow": "#dcae62", "brightBlue": "#7f9fc4", "brightMagenta": "#c49bb4", "brightCyan": "#8fb8b0", "brightWhite": "#ffffff" }

Env HOME "/tmp/seek-demo"

Type `seek "how do I find a goroutine leak?"`
Sleep 400ms
Enter
# Fixed waits: VHS cannot read the screen once the answer scrolls. Check the
# recording and raise these if the model was slow.
# The model thinks for 20 to 30 seconds. The middle of each wait happens
# off camera, so the recording shows the thinking start and the answer land.
Sleep 7s
Hide
Sleep 22s
Show
Sleep 5s
Screenshot poster.png

# A free model can refuse a second request that follows too soon, so the
# wait for its limit to reset happens off camera.
Hide
Sleep 50s
Show

# A follow-up that reshapes the answer reuses its sources.
Type "make that shorter"
Sleep 400ms
Enter
Sleep 6s
Hide
Sleep 24s
Show
Sleep 4s

# The full-screen reader.
Ctrl+O
Sleep 4s
Ctrl+O
Sleep 1s
