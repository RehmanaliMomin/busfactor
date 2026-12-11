# Render with: vhs docs/demo.tape   (from the repository root)
# Uses a synthetic repository with made-up people (see tools/mkdemo).
Output docs/demo.gif

Set Shell "bash"
Set FontSize 14
Set Width 1280
Set Height 960
Set Padding 20
Set Theme "Catppuccin Mocha"
Set TypingSpeed 45ms

Hide
Type `eval "$(./scripts/demo-setup.sh)" && export PS1='$ ' && clear`
Enter
Sleep 8s
Show

Type "busfactor --top 6 --max-dirs 8"
Sleep 400ms
Enter
Sleep 7s

Type `clear && busfactor --serious --fail-under 2 --critical 'payments/**' --critical 'legacy/**' | tail -5; echo "exit code: ${PIPESTATUS[0]}"`
Sleep 400ms
Enter
Sleep 5s
