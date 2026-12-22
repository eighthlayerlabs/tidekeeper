# README hero: an old image production still runs survives the plan.
Output docs/assets/demos/quickstart.gif
Source docs/demos/style.tape

Hide
Type "source /vhs/docs/demos/env.sh" Enter
Sleep 2s
Show

Hide
Type `say "Ahoy. This is the harbor: two repositories, eleven images, some of them very old."` Enter
Show
Wait
Hide
Type `say "Today's policy: anything older than 30 days goes out with the tide. First, check the chart."` Enter
Show
Wait
Sleep 500ms

Type "tidekeeper-oci validate --config tidekeeper.yaml --output-format table"
Sleep 400ms
Enter
Wait
Sleep 2.5s

Hide
Type `say "Offline, no network, nothing touched. Now the plan. A plan only looks; it never deletes."` Enter
Show
Wait
Sleep 1s
Ctrl+L
Sleep 300ms

Type "tidekeeper-oci plan --config tidekeeper.yaml --output-format table"
Sleep 400ms
Enter
Wait
Sleep 3s

Hide
Type `say "demo/web v1.0.0 is 120 days old. Overboard? Not today: prod-eu still runs it."` Enter
Show
Wait
Hide
Type `say "Old is a reason. In use is a veto."` Enter
Show
Wait
Sleep 2s

Hide
Ctrl+L
Type "tidemark" Enter
Show
Sleep 5s
