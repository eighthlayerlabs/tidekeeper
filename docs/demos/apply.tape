# Applying a plan: the reviewed flow, two keys, and a rollback during review.
Output docs/assets/demos/apply.gif
Source docs/demos/style.tape

Hide
Type "source /vhs/docs/demos/env.sh" Enter
Sleep 2s
Show

Hide
Type `say "Time to sail. First a plan, saved to a file for someone to review."` Enter
Show
Wait
Sleep 300ms

Type "tidekeeper-oci plan --config tidekeeper.yaml --output-file plan.json"
Sleep 400ms
Enter
Wait
Sleep 1s

Hide
Type `say "While it waits for review, prod-eu rolls back to api main-101, and its collector reports it."` Enter
Show
Wait
Sleep 300ms

Type "cp snapshots/prod-rollback.json prod-usage.json"
Sleep 300ms
Enter
Wait
Sleep 800ms

Hide
Type `say "Approved. Apply the reviewed plan. The policy key is set; the deployment key is not."` Enter
Show
Wait
Sleep 300ms

Type "tidekeeper-oci apply --config tidekeeper.yaml --plan-file plan.json --output-format table"
Sleep 400ms
Enter
Wait
Sleep 2.5s

Hide
Type `say "One key is a suggestion. Two keys are a decision."` Enter
Show
Wait
Sleep 1s
Ctrl+L

Type "tidekeeper-oci apply --config tidekeeper.yaml --plan-file plan.json --apply --output-format table --verbose"
Sleep 400ms
Enter
Wait
Sleep 3.5s

Hide
Type `say "main-101 was in the reviewed plan, but prod-eu runs it again: skipped. Approval can only narrow."` Enter
Show
Wait
Hide
Type `say "The rest went out with the tide. Run it again and there is nothing left to take."` Enter
Show
Wait
Sleep 300ms

Type "tidekeeper-oci apply --config tidekeeper.yaml --apply --output-format table | head -3"
Sleep 400ms
Enter
Wait
Sleep 3s

Hide
Ctrl+L
Type "tidemark" Enter
Show
Sleep 4s
