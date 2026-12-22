# Getting started: validation catches a typo and refuses a reckless rule.
Output docs/assets/demos/validate.gif
Source docs/demos/style.tape

Hide
Type "source /vhs/docs/demos/env.sh" Enter
Sleep 2s
Show

Hide
Type `say "Every voyage starts with the chart. This one has a typo in it."` Enter
Show
Wait
Sleep 300ms

Type "tidekeeper-oci validate --config typo.yaml --output-format table"
Sleep 400ms
Enter
Wait
Sleep 2.5s

Hide
Type `say "olderThanDayz. One letter, caught offline, before anything touched the network."` Enter
Show
Wait
Sleep 1.2s
Ctrl+L

Hide
Type `say "This next chart is spelled perfectly. It is also a terrible idea."` Enter
Show
Wait
Sleep 300ms

Type "grep -A1 'id: stable' overeager.yaml"
Sleep 300ms
Enter
Wait
Sleep 1.5s

Type "tidekeeper-oci validate --config overeager.yaml --output-format table"
Sleep 400ms
Enter
Wait
Sleep 3s

Hide
Type `say "Every image tagged stable, no age, count or size bound? The keeper says no."` Enter
Show
Wait
Hide
Type `say "Opting in takes an explicit flag. If it is reckless, at least make it deliberate."` Enter
Show
Wait
Sleep 2s

Hide
Ctrl+L
Type "tidemark" Enter
Show
Sleep 4s
