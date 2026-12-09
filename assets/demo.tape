# Records the demo gif and assets/reader.png with VHS
# (https://github.com/charmbracelet/vhs).
#
# Run it from a Go project directory, with seek on PATH and a working config
# in the demo home set below:
#
#   cd /tmp/seek-demo/api && vhs /path/to/seek/assets/demo.tape
#
# On a busy machine VHS captures fewer frames than it should, and the result
# plays too fast. Compare the gif's length with the visible time in this
# tape (about 32s); if it is shorter, put setpts=<ratio>*PTS first in the
# filter below. site.tape's video needs the same.
#
# Then shrink the gif and scale the screenshot into assets/:
#
#   ffmpeg -i seek_demo.gif -vf "fps=20,scale=1200:-1:flags=lanczos,split[a][b];[a]palettegen=max_colors=96:stats_mode=diff[p];[b][p]paletteuse=dither=none:diff_mode=rectangle" assets/seek_demo.gif
#   ffmpeg -i reader.png -vf "scale=1200:-1" assets/reader.png

Output seek_demo.gif
Require seek

Set Shell "bash"
Set FontSize 24
Set Width 1600
Set Height 1000
Set Padding 36
Set Framerate 20
Set TypingSpeed 40ms
Set Theme { "name": "hanga", "background": "#151311", "foreground": "#ece3cf", "cursor": "#e66a4a", "selection": "#38332c", "black": "#151311", "red": "#e66a4a", "green": "#9db27c", "yellow": "#dcae62", "blue": "#7f9fc4", "magenta": "#c49bb4", "cyan": "#8fb8b0", "white": "#ece3cf", "brightBlack": "#8f877a", "brightRed": "#e77c5e", "brightGreen": "#9db27c", "brightYellow": "#dcae62", "brightBlue": "#7f9fc4", "brightMagenta": "#c49bb4", "brightCyan": "#8fb8b0", "brightWhite": "#ffffff" }

Env HOME "/tmp/seek-demo"

Type `seek "what is a goroutine leak and how do I find one?"`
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
Sleep 6s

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
Sleep 3s
Screenshot reader.png
# The screenshot is taken on the next frame; without this wait the key
# below can land first and the image comes out blank.
Sleep 500ms
Ctrl+O
Sleep 1s
Ctrl+C
Sleep 500ms
