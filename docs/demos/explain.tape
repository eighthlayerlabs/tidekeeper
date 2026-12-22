# Getting started: explain shows every effective setting and its origin.
Output docs/assets/demos/explain.gif
Source docs/demos/style.tape

Hide
Type "source /vhs/docs/demos/env.sh" Enter
Sleep 2s
Show

Hide
Type `say "Why is minAge 7d? Who decided dryRun? A keeper keeps a logbook."` Enter
Show
Wait
Sleep 300ms

Type "tidekeeper-oci explain --config tidekeeper.yaml --repository demo/web --output-format table"
Sleep 400ms
Enter
Wait
Sleep 3s

Hide
Type `say "Every setting, and where it came from: binary, defaults, registry, repository."` Enter
Show
Wait
Sleep 1s
Ctrl+L

Hide
Type `say "The environment gets a say too. Let us ask for more caution here, and less there."` Enter
Show
Wait
Sleep 300ms

Type "export TIDEKEEPER_SAFEGUARDS_MIN_KEEP=5 TIDEKEEPER_SAFEGUARDS_MIN_AGE=1d"
Sleep 300ms
Enter
Wait
Type "tidekeeper-oci explain --config tidekeeper.yaml --repository demo/web --output-format table | grep safeguards.min"
Sleep 400ms
Enter
Wait
Sleep 3s

Hide
Type `say "minKeep 5 is stricter: it wins, and the logbook says env. minAge 1d would loosen: ignored."` Enter
Show
Wait
Hide
Type `say "The environment may tighten the ropes. It may never loosen them."` Enter
Show
Wait
Sleep 2s

Hide
Ctrl+L
Type "tidemark" Enter
Show
Sleep 4s
