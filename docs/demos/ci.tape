# Plans in pull requests: what the CI job runs, and the Markdown it posts.
Output docs/assets/demos/ci.gif
Source docs/demos/style.tape

Hide
Type "source /vhs/docs/demos/env.sh" Enter
Sleep 2s
Show

Hide
Type `say "Someone proposes a new policy in a pull request. The CI job checks it before anyone merges."` Enter
Show
Wait
Sleep 500ms

Type "tidekeeper-oci validate --config tidekeeper.yaml --output-format table"
Sleep 400ms
Enter
Wait
Sleep 2s

Hide
Type `say "Then it plans, in Markdown, for the pull request comment. Planning never deletes."` Enter
Show
Wait
Sleep 1s
Ctrl+L
Sleep 300ms

Type "tidekeeper-oci plan --config tidekeeper.yaml --output-format markdown --output-file plan.md"
Sleep 400ms
Enter
Wait
Type "head -n 28 plan.md"
Sleep 400ms
Enter
Wait
Sleep 3.5s

Hide
Type `say "Reviewers read what would go, and why, before it is the law of the harbor."` Enter
Show
Wait
Sleep 2s

Hide
Ctrl+L
Type "tidemark" Enter
Show
Sleep 5s
