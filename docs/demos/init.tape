# The configuration assistant: a few answers, a validated file, the steps.
Output docs/assets/demos/init.gif
Source docs/demos/style.tape

Hide
Type "source /vhs/docs/demos/env.sh" Enter
Sleep 2s
Show

Hide
Type `say "New harbor, new keeper. No need to write the chart by hand: the assistant asks, you answer."` Enter
Show
Wait
Sleep 500ms

Type "tidekeeper-init -output new.yaml"
Sleep 400ms
Enter
Sleep 2s
Type "oci" Enter
Sleep 700ms
Type "main" Enter
Sleep 600ms
Type "registry.example.com" Enter
Sleep 600ms
Enter
Sleep 900ms
Type "basic" Enter
Sleep 700ms
Type "ci" Enter
Sleep 700ms
Enter
Sleep 900ms
Enter
Sleep 500ms
Enter
Sleep 500ms
Enter
Sleep 500ms
Enter
Sleep 500ms
Type "release-" Enter
Sleep 500ms
Enter
Sleep 500ms
Enter
Sleep 500ms
Enter
Sleep 700ms
Enter
Sleep 500ms
Type "prod-eu" Enter
Sleep 700ms
Enter
Sleep 400ms
Enter
Sleep 400ms
Enter
Wait
Sleep 3s

Hide
Type `say "Written only because it passed validation. The secret? Never asked: only where it will live."` Enter
Show
Wait
Sleep 1s
Ctrl+L
Sleep 300ms

Type "grep -A3 -E 'authRef|rules' new.yaml"
Sleep 400ms
Enter
Wait
Sleep 3s

Hide
Type `say "And the setup steps, from the same guide as the docs: what to create, what to grant, how to check."` Enter
Show
Wait
Sleep 1s
Ctrl+L
Sleep 300ms

Type "grep -E '^#|^- `' new.setup.md | head -12"
Sleep 400ms
Enter
Wait
Sleep 4s

Hide
Ctrl+L
Type "tidemark" Enter
Show
Sleep 5s
