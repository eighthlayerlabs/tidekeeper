# Cluster access guide: push topology, a cleaner that never sees the cluster.
Output docs/assets/demos/push.gif
Source docs/demos/style.tape

Hide
Type "source /vhs/docs/demos/env.sh" Enter
Sleep 2s
Show

Hide
Type `say "prod-eu keeps its API server private. The cleaner cannot reach it, and it does not need to."` Enter
Show
Wait
Hide
Type `say "Inside the cluster, a small CronJob reads the workloads and leaves a note in the registry."` Enter
Show
Wait
Sleep 300ms

Type "tidekeeper-oci collect --config collect.yaml --cluster prod-eu --publish tidekeeper-registry:5000/tidekeeper/usage:prod-eu"
Sleep 400ms
Enter
Wait
Sleep 1s

Hide
Type `say "One note per cluster, stored as an OCI artifact. Now the cleaner's chart:"` Enter
Show
Wait
Sleep 300ms

Type "grep -A2 usageSources cleaner.yaml"
Sleep 300ms
Enter
Wait
Sleep 2s

Hide
Type `say "No clusters, no kubeconfig, no network path. Just the note."` Enter
Show
Wait
Sleep 1s
Ctrl+L

Type "tidekeeper-oci plan --config cleaner.yaml --output-format table"
Sleep 400ms
Enter
Wait
Sleep 3s

Hide
Type `say "v1.0.0 stays: shop/web in prod-eu still points at it, even scaled to zero."` Enter
Show
Wait
Hide
Type `say "Same decisions as reading the cluster directly. A different route, the same tide."` Enter
Show
Wait
Sleep 2s

Hide
Ctrl+L
Type "tidemark" Enter
Show
Sleep 4s
