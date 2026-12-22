"""Build tidekeeper's isometric diagrams into docs/assets/illustrations/.

    python3 docs/illustrations/build.py [scene...]    (or: make illustrations)

Every scene is code: labels are exact, colours are the brand's, and the SVGs
are regenerated rather than edited. Style: docs/illustrations/README.md.
"""

import pathlib
import sys

sys.path.insert(0, str(pathlib.Path(__file__).parent))
import iso  # noqa: E402
from iso import (  # noqa: E402
    CLOUD, CUBE, FOAM, KEEPER, MACHINE, MONO, POD, SAND, SKY, SLATE,
    arrow, badge, fog, ghost, header, label, slab, steps,
)

OUT = pathlib.Path(__file__).resolve().parents[2] / "docs" / "assets" / "illustrations"
W, H = 1600, 1000


FIT_BOX = (40, 150, 1030, 930)  # where the world goes, left of the steps panel
_layout = {"unit": 44.0, "origin": (0.0, 0.0)}


def scene(origin=None, unit=None):
    """A scene laid out with the current fitted unit and origin (see fitted)."""
    s = iso.Scene(W, H, origin=_layout["origin"], unit=_layout["unit"])
    iso.background(s)
    return s


def fitted(fn):
    """Build a scene twice: measure it, then draw it scaled into FIT_BOX.
    Geometry scales; text keeps its size."""
    _layout.update(unit=44.0, origin=(0.0, 0.0))
    probe = fn()[0]
    bx0, by0, bx1, by1 = probe.bounds
    m = 60
    bx0, by0, bx1, by1 = bx0 - m, by0 - m, bx1 + m, by1 + m
    x0, y0, x1, y1 = FIT_BOX
    k = min((x1 - x0) / (bx1 - bx0), (y1 - y0) / (by1 - by0), 1.6)
    _layout.update(unit=44.0 * k, origin=(x0 + ((x1 - x0) - (bx1 - bx0) * k) / 2 - bx0 * k,
                                          y0 + ((y1 - y0) - (by1 - by0) * k) / 2 - by0 * k))
    return fn()


def at(h, v, z=0.0):
    """World point for a screen position: h units to the right, v units down."""
    return (h + v, v - h, z)


def place_slab(s, h, v, w, d, name=None, sub=None, depth=None):
    """A platform centred at screen position (h, v)."""
    x, y, _ = at(h, v)
    slab(s, x - w / 2, y - d / 2, w, d, name, sub=sub, depth=depth)


def place_box(s, h, v, size, colors, z=0.0, height=None, depth=None):
    """A box centred at screen position (h, v); returns its crown, the
    highest point on screen, where labels and badges go."""
    x, y, _ = at(h, v)
    hh = height if height is not None else size
    s.box(x - size / 2, y - size / 2, z, size, size, hh, colors, depth=depth)
    return (x - size / 2, y - size / 2, z + hh)


def tide_line(s, a, b):
    s.line(a, b, SAND, 4, depth=-20, dash="14 10")


def cube(s, x, y, size=1.3, z=0.0):
    s.box(x, y, z, size, size, size, CUBE)


def decide():
    s = scene((330, 300))
    slab(s, 0, 0, 13, 5, "registry · demo/web, demo/api")
    tide_line(s, (8.2, 0, 0.01), (8.2, 5, 0.01))
    for x in (0.6, 2.8, 5.2):
        cube(s, x, 1.6)
    ghost(s, 9.0, 1.6, 0, 1.3)
    ghost(s, 11.4, 1.6, 0, 1.3)
    label(s, (1.25, 1.6, 2.3), "v1.0.0 · 120d", dy=-6)
    label(s, (3.45, 1.6, 2.3), "release-1", dy=-6)
    label(s, (5.85, 1.6, 2.3), "v1.3.0 · 1d", dy=-6)
    label(s, (9.65, 1.6, 2.3), "v1.1.0 · 60d", SLATE, dy=-6)
    label(s, (12.05, 1.6, 2.3), "main-100 · 90d", SLATE, dy=-6)
    slab(s, 0, 8.5, 4.5, 3.2, "cluster prod-eu")
    s.box(1.6, 9.6, 0, 1.0, 1.0, 0.8, POD)
    label(s, (2.1, 10.6, 0.0), "shop/web", SKY, dy=34)
    arrow(s, (2.1, 9.6, 0.8), (1.25, 2.9, 0.2), SKY, label="runs v1.0.0", bend=-30)
    badge(s, (3.45, 1.6, 2.3), 1, dy=-38)
    badge(s, (1.25, 1.6, 2.3), 2, dy=-38)
    badge(s, (5.85, 1.6, 2.3), 4, dy=-38)
    badge(s, (10.85, 1.6, 2.3), 5, dy=-70)
    steps(s, [
        ("Rules vote", "Each rule votes keep or delete; any keep wins. release-1 is kept by keep: {tagPrefix: release-}."),
        ("Protections veto", "In use, unknown usage, protected references, locked images: never removed. prod-eu runs v1.0.0, so 120 days old or not, it stays."),
        ("Children follow", "A kept multi-arch index keeps every child manifest."),
        ("Safeguards limit", "minAge, minKeep and maxDeletePercent cap what is left. v1.3.0 is one day old."),
        ("Below the line", "Only what every step let through is deleted: v1.1.0 and main-100."),
    ])
    header(s, "How tidekeeper decides", "Rules vote, protections veto, safeguards limit.", "Old is a reason. In use is a veto.")
    return s, "How tidekeeper decides", "Five images in a registry. A workload in cluster prod-eu runs v1.0.0, which is kept although it is 120 days old; release-1 is kept by a rule, v1.3.0 by minAge; v1.1.0 and main-100 fall below the tide line."


def failclosed():
    s = scene((330, 300))
    slab(s, 0, 0, 13, 5, "registry")
    tide_line(s, (8.2, 0, 0.01), (8.2, 5, 0.01))
    for x in (0.6, 2.8, 5.2, 9.0, 11.0):
        cube(s, x, 1.6)
    label(s, (10.65, 1.6, 2.3), "both: unknown-usage", SAND, dy=-6, dx=30)
    slab(s, 0, 8.5, 4.5, 3.2, "cluster prod-eu")
    s.box(1.6, 9.6, 0, 1.0, 1.0, 0.8, POD)
    arrow(s, (2.1, 9.6, 0.8), (1.25, 2.9, 0.2), SKY, label="answers", bend=-30)
    slab(s, 7.5, 8.5, 4.5, 3.2, "cluster prod-us")
    s.box(9.1, 9.6, 0, 1.0, 1.0, 0.8, POD)
    fog(s, (9.6, 10.1, 0.6), 150, 70)
    arrow(s, (9.6, 9.4, 0.8), (9.65, 2.9, 0.2), SLATE, dash="6 8", label="no answer", bend=20)
    badge(s, (2.1, 10.1, 1.0), 1, dy=-40)
    badge(s, (9.6, 10.1, 1.0), 2, dy=-80)
    badge(s, (10.65, 1.6, 2.3), 3, dy=-44, dx=30)
    steps(s, [
        ("Every consumer answers", "Preflight checks each cluster and snapshot: network, TLS, identity, RBAC and freshness."),
        ("Silence is not 'unused'", "prod-us cannot be read. Its usage is unknown, not empty."),
        ("Nothing leaves", "Images it could be running become unknown-usage, and apply is blocked for the registry. The tide waits."),
        ("Explicit exceptions only", "A fresh lastSnapshot of that cluster (within maxAge), or acknowledgeUnmonitoredClusters with a written reason."),
    ])
    header(s, "When a cluster does not answer", "tidekeeper fails closed: unknown usage protects.", "Fog is not an empty sea.")
    return s, "Fail closed", "Cluster prod-eu answers; cluster prod-us is in fog and does not. Images below the tide line that would have been deleted are kept as unknown-usage."


def topology():
    s = scene()
    place_slab(s, 0, 0, 9, 4, "registry")
    for k, hh in enumerate((-2.2, -0.6, 1.0)):
        place_box(s, hh, -0.2 + k * 0.0, 1.1, CUBE)
    note = place_box(s, 2.6, 0.2, 0.9, KEEPER)
    label(s, note, "usage:prod-eu", SAND, dy=-12)
    # Pull, on the left.
    place_slab(s, -7, 5, 4, 4, "pull · cleaner")
    cleaner = place_box(s, -7, 5, 1.2, KEEPER)
    label(s, cleaner, "tidekeeper plan", SAND, dy=-4, dx=-86)
    place_slab(s, -7, 12, 4, 4, "cluster staging")
    api = place_box(s, -7, 12, 1.1, MACHINE)
    label(s, api, "API server", FOAM, dy=-4, dx=-62)
    arrow(s, at(-7, 11.2, 1.1), at(-7, 6.2, 0.4), SKY, label="read workloads")
    arrow(s, at(-6.2, 4.6, 1.2), at(-2.6, 0.4, 0.8), SKY, label="list, plan", bend=-30)
    # Push, on the right.
    place_slab(s, 6, 9, 4.5, 4.5, "cluster prod-eu", sub="private API server")
    collector = place_box(s, 6, 9, 1.2, KEEPER)
    label(s, collector, "collect (CronJob)", SAND, dy=-4, dx=104)
    arrow(s, at(5.6, 8.0, 1.0), at(2.8, 1.0, 0.6), SAND, label="publish OCI artifact", bend=-20)
    s.text(s.p(*at(-7, 1.6, 2.6)), "PULL", 15, SKY, 800, "middle", MONO)
    s.text(s.p(*at(6, 5.6, 2.6)), "PUSH", 15, SAND, 800, "middle", MONO)
    badge(s, cleaner, 1, dy=-48)
    badge(s, collector, 2, dy=-48)
    badge(s, note, 3, dy=-46)
    steps(s, [
        ("Pull", "The cleaning run reads every API server itself: it needs a network path and a read-only identity per cluster. Usage is as fresh as the plan."),
        ("Push", "A CronJob in each cluster runs collect --publish: one OCI artifact per cluster in the registry. Nothing crosses into the cluster."),
        ("The cleaner reads notes", "snapshot.oci usage sources: no kubeconfig, no network path to any cluster. As fresh as the last note (maxAge, default 1h)."),
        ("Mix them", "Reachable clusters by pull, private ones by push. One owner per registry either way."),
    ])
    header(s, "Pull or push", "Two routes for the same usage, chosen per cluster.", "Same tide, two routes.")
    return s, "Pull and push topologies", "Left: a cleaning run reads a cluster's API server directly. Right: a private cluster runs collect and publishes its usage as an OCI artifact into the registry, which the cleaner reads."


def twokeys():
    s = scene()
    place_slab(s, -9, -3, 4, 4, "reviewed plan.json")
    place_slab(s, -9, 7, 4, 4, "fresh plan (now)")
    for hh in (-9.9, -8.1):
        x, y, _ = at(hh, -3.4)
        ghost(s, x - 0.45, y - 0.45, 0, 0.9)
        x, y, _ = at(hh, 6.6)
        ghost(s, x - 0.45, y - 0.45, 0, 0.9)
    x, y, _ = at(-9, -1.6)
    ghost(s, x - 0.45, y - 0.45, 0, 0.9)
    label(s, at(-9, -5, 1.0), "deletes v1.1.0 · main-100 · main-101", SLATE, size=12, dy=-12)
    label(s, at(-9, 5, 1.0), "deletes v1.1.0 · main-100", SLATE, size=12, dy=-12)
    gate = place_box(s, -2, 2, 1.6, MACHINE, height=2.0)
    k1 = place_box(s, -2.5, 1.6, 0.5, KEEPER, z=2.0)
    k2 = place_box(s, -1.5, 2.4, 0.5, KEEPER, z=2.0)
    label(s, k1, "dryRun: false", SAND, dy=-12, dx=-56)
    label(s, k2, "--apply", SAND, dy=-10, dx=50)
    arrow(s, at(-7.6, -2.4, 0.4), at(-3.0, 1.4, 1.0), SKY, bend=-10)
    arrow(s, at(-7.6, 6.4, 0.4), at(-3.0, 2.8, 1.0), SKY, bend=10)
    place_slab(s, 6, 0, 6, 4, "registry")
    kept = place_box(s, 4.2, -0.4, 1.1, CUBE)
    for hh in (6.2, 8.0):
        x, y, _ = at(hh, 0.2)
        ghost(s, x - 0.55, y - 0.55, 0, 1.1)
    label(s, kept, "main-101 · skipped-changed", SAND, size=12, dy=-12)
    arrow(s, at(-1.0, 2.0, 1.6), at(6.6, 0.8, 0.8), SAND, label="delete, one by one", bend=-40)
    place_slab(s, 1.5, 8, 4, 4, "cluster prod-eu")
    pod = place_box(s, 1.5, 8, 1.0, POD, height=0.8)
    arrow(s, at(1.9, 7.2, 0.8), at(4.0, 0.9, 0.3), SKY, label="rolled back: runs main-101", bend=20)
    badge(s, at(-9, -5, 1.0), 1, dy=-44)
    badge(s, gate, 2, dy=-90)
    badge(s, at(-9, 5, 1.0), 3, dy=-44)
    badge(s, kept, 4, dy=-46)
    steps(s, [
        ("Plan, then review", "plan --output-file plan.json; a person reads it. Nothing is deleted by planning."),
        ("Two keys", "dryRun: false in the policy and --apply in the deployment. Missing either: nothing is deleted, and the report says which."),
        ("A fresh plan", "apply plans again with today's inventory and usage."),
        ("Only the overlap", "Deleted only if both plans delete it with the same tags. main-101 went back into use during the review: skipped."),
        ("Revalidate, then act", "Tags resolved again right before each action; untags, then indexes, then manifests, one at a time."),
    ])
    header(s, "Applying a plan", "Approval can only narrow what is deleted, never widen it.", "One key is a suggestion. Two keys are a decision.")
    del pod
    return s, "Two keys", "A reviewed plan and a fresh plan pass a gate with two keys, dryRun false and --apply. Only deletions in both plans reach the registry; main-101, which a cluster started running again, is skipped."


def lease():
    s = scene()
    place_slab(s, 0, -3, 8, 4, "registry")
    for hh in (-2, 0, 2):
        place_box(s, hh, -3.2, 1.1, CUBE)
    place_slab(s, 0, 6, 12, 5, "namespace tidekeeper")
    a = place_box(s, -3.6, 5.2, 1.2, KEEPER)
    b = place_box(s, 3.6, 5.2, 1.2, KEEPER)
    lz = place_box(s, 0, 7.4, 1.0, MACHINE, height=0.5)
    label(s, a, "run A", SAND, dy=-12)
    label(s, b, "run B", SAND, dy=-12)
    label(s, at(0, 7.4, 0), "Lease tidekeeper-73b226d02e", FOAM, size=12, dy=46)
    arrow(s, at(-3.0, 6.0, 0.6), at(-0.8, 7.4, 0.4), SAND, label="holds · renews 20 s", bend=-20, label_at=0.45)
    arrow(s, at(3.0, 6.0, 0.6), at(0.8, 7.4, 0.4), SLATE, dash="6 8", label="busy", bend=20)
    arrow(s, at(-3.6, 4.4, 1.2), at(-1.4, -2.2, 0.8), SAND, label="deletes", bend=-30)
    label(s, at(3.6, 5.2, 0), "skipped-locked · exit 90", SLATE, size=12, dy=52)
    badge(s, lz, 1, dy=-40, dx=-70)
    badge(s, a, 2, dy=-48)
    badge(s, b, 3, dy=-48)
    steps(s, [
        ("One lock per registry", "Named tidekeeper-<hash of provider and endpoint>: the same name for every run of that registry."),
        ("In a pod: a Lease", "Created, or taken over once expired (60 s). Renewed every 20 s while deleting."),
        ("Busy means hands off", "The second run touches nothing: skipped-locked, exit 90 when every registry was busy."),
        ("Lost means stop", "If the Lease cannot be renewed, or another run takes it, no further deletion starts."),
        ("Locally: flock", "The kernel releases it when the process dies, so a crash never leaves a stale lock."),
    ])
    header(s, "One keeper per registry", "Runs of the same registry never delete at the same time.", "One lantern per lighthouse.")
    return s, "Locks and leases", "Two runs of tidekeeper in one namespace; run A holds the registry's Lease and deletes, run B finds it busy and is skipped."


def indexes():
    s = scene()
    place_slab(s, 0, 0, 12, 12, "registry · demo/api")
    tide_line(s, at(0, -5.4, 0.01), at(0, 5.4, 0.01))
    raft = ("#2c5282", "#234673", "#1c3a61")
    gone = ("#223f63", "#1b3554", "#162c47")
    # Kept: the index (a raft) and its children.
    place_box(s, -3.0, 0, 4.0, raft, height=0.25, depth=-58)
    c1 = place_box(s, -3.9, -0.2, 1.2, CUBE, z=0.25)
    c2 = place_box(s, -2.1, 0.2, 1.2, CUBE, z=0.25)
    label(s, at(-3.0, -2.4, 0.6), "release-multi (index) · kept by rule", FOAM, size=12, dy=-10)
    label(s, at(-3.9, 0.6, 0.25), "amd64", SKY, size=12, dy=26)
    label(s, at(-2.1, 1.0, 0.25), "arm64", SKY, size=12, dy=26)
    # Gone: an old index and its children, index first.
    place_box(s, 3.0, 0, 4.0, gone, height=0.25, depth=-58)
    x, y, _ = at(2.1, -0.2)
    ghost(s, x - 0.6, y - 0.6, 0.25, 1.2)
    x, y, _ = at(3.9, 0.2)
    ghost(s, x - 0.6, y - 0.6, 0.25, 1.2)
    label(s, at(3.0, -2.4, 0.6), "multi-old (index) · 90 days", SLATE, size=12, dy=-10)
    label(s, at(3.0, 2.2, 0.25), "1st the index · 2nd its children", SAND, size=12, dy=30)
    badge(s, at(-3.0, -2.4, 0.6), 1, dy=-44)
    badge(s, at(-3.0, 2.2, 0.25), 2, dy=46)
    badge(s, at(3.0, -2.4, 0.6), 3, dy=-44)
    steps(s, [
        ("An index points to children", "A multi-arch image is an index plus one manifest per platform, usually untagged."),
        ("A kept index keeps its children", "Untagged and old, they are still protected: 'child of kept index'."),
        ("Index first", "When an index goes, apply deletes it before its children, so no pullable index ever points to a missing manifest."),
    ])
    header(s, "Multi-arch images", "Children follow their index.", "A kept index keeps its crew.")
    return s, "Multi-arch indexes", "A kept index protects its amd64 and arm64 children. An old index beyond the tide line is deleted first, then its children."


def aks():
    s = scene()
    place_slab(s, -5, 2, 8, 8, "AKS cluster")
    api = place_box(s, -8.2, -0.6, 1.5, MACHINE)
    pod = place_box(s, -3.6, 3.4, 1.4, KEEPER)
    label(s, api, "API server", FOAM, dy=-4, dx=-62)
    label(s, at(-3.6, 3.4, 0), "tidekeeper pod", SAND, dy=48)
    label(s, at(-3.6, 3.4, 0), "ServiceAccount tidekeeper", SLATE, size=12, dy=66)
    entra = place_box(s, 5, -5, 1.8, CLOUD)
    label(s, entra, "Microsoft Entra ID", "#ddd6fe", dy=-12)
    place_slab(s, 6, 6, 7, 5, "Azure Container Registry")
    for hh in (4.4, 6.0, 7.6):
        place_box(s, hh, 5.6, 1.1, CUBE)
    arrow(s, at(-4.4, 3.0, 0.8), at(-7.4, 0.1, 1.0), SKY, label="list workloads", bend=30, label_at=0.55)
    arrow(s, at(-2.9, 2.6, 1.4), at(4.2, -4.4, 1.2), "#c4b5fd", label="federated token", bend=-40)
    arrow(s, at(4.6, -4.0, 0.6), at(-2.6, 3.0, 0.9), "#c4b5fd", label="Entra token", bend=-30)
    arrow(s, at(-2.6, 3.8, 0.9), at(4.0, 5.4, 0.8), SAND, label="exchange → ACR token", bend=-20)
    arrow(s, at(4.0, 6.8, 0.3), at(-2.8, 4.2, 0.4), SAND, label="list · revalidate · delete", bend=-25)
    badge(s, api, 1, dy=-46)
    badge(s, entra, 2, dy=-48)
    badge(s, at(0.7, 4.6, 0.9), 3, dy=-40)
    badge(s, at(6, 5.6, 1.1), 4, dy=-46)
    steps(s, [
        ("Read the cluster", "The pod's projected ServiceAccount token, re-read on rotation; a read-only ClusterRole (get, list) and a Role for Leases only."),
        ("No stored secret", "Workload ID: the webhook mounts a federated token; Entra ID trades it for an access token for containerregistry.azure.net."),
        ("ACR tokens", "POST /oauth2/exchange gives an ACR refresh token; POST /oauth2/token gives a short-lived token per repository and action."),
        ("Least privilege", "AcrPull to plan, plus AcrDelete to apply. Other registries: GET /v2/, a 401 challenge, a bearer token per scope."),
    ])
    header(s, "Inside AKS", "How tidekeeper reads the cluster and reaches the registry.", "No stored secrets: the cluster vouches for the pod.")
    return s, "tidekeeper in AKS", "The tidekeeper pod reads its cluster's API server with its ServiceAccount, trades a federated token at Microsoft Entra ID for an access token, exchanges it for ACR tokens and lists, revalidates and deletes in Azure Container Registry."


def writeoci():
    s = scene()
    place_slab(s, -8, 3, 4, 4, "cluster prod-eu")
    col = place_box(s, -8, 3, 1.2, KEEPER)
    label(s, col, "collect --publish", SAND, dy=-12)
    place_slab(s, 3, 2, 12, 8, "registry · tidekeeper/usage")
    layer = place_box(s, -1, 3.6, 1.3, KEEPER)
    cfg = place_box(s, 0.6, 4.6, 0.6, MACHINE)
    label(s, layer, "layer: snapshot JSON", SAND, size=12, dy=-12)
    label(s, cfg, "config: {}", SLATE, size=12, dy=-10)
    man = place_box(s, 4.2, 2.2, 2.4, ("#e0f2fe", "#bae6fd", "#7dd3fc"), height=0.3)
    label(s, man, "manifest · artifactType", FOAM, size=12, dy=-14)
    tag = place_box(s, 7.6, 0.2, 0.7, KEEPER, height=0.5)
    label(s, tag, "tag prod-eu", SAND, size=12, dy=-12)
    arrow(s, at(-7.2, 2.8, 0.8), at(-1.8, 3.2, 0.8), SAND, label="HEAD, then PUT blobs", bend=-30)
    arrow(s, at(-0.4, 3.4, 1.0), at(3.2, 2.2, 0.3), SKY, bend=-10)
    arrow(s, at(0.9, 4.4, 0.5), at(3.6, 3.0, 0.2), SKY, bend=10)
    arrow(s, at(7.2, 0.4, 0.4), at(5.4, 1.4, 0.3), SAND, bend=10)
    badge(s, layer, 1, dy=-48)
    badge(s, man, 2, dy=-52)
    badge(s, tag, 3, dy=-44)
    steps(s, [
        ("Blobs first", "The snapshot JSON as the only layer, of media type application/vnd.tidekeeper.usage.snapshot.v1+json, and the empty config {}. Blobs already there are not uploaded again."),
        ("Then the manifest", "An OCI image manifest whose artifactType is the snapshot type, pointing to both blobs by digest."),
        ("One tag per cluster", "prod-eu, prod-us... each collector rewrites only its own tag, so collectors never need a lock."),
        ("Read with suspicion", "Readers check the type, cap the size at 64 MiB and verify the digest. Rules never evaluate these artifacts."),
    ])
    header(s, "Writing to an OCI registry", "How collect stores usage as an OCI artifact.", "Leave a note, not a mess.")
    return s, "OCI artifact", "collect pushes the snapshot layer and an empty config as blobs, then a manifest with the snapshot artifactType, tagged with the cluster name."


def clock():
    s = scene()
    slab(s, 0, 0, 22, 2.4, "time · log scale")
    marks = [
        (1.0, "−7d", "minAge"),
        (5.0, "−24h", "planMaxAge"),
        (8.6, "−6h", "maxAge warning"),
        (11.8, "−1h", "snapshot maxAge"),
        (14.6, "−60 s", "Lease"),
        (16.8, "±5 min", "skew limit"),
    ]
    for x, t, what in marks:
        s.box(x, 0.9, 0, 0.22, 0.6, 1.1, MACHINE)
        label(s, (x + 0.1, 1.2, 1.2), t, FOAM, size=14, dy=-30)
        label(s, (x + 0.1, 1.2, 1.2), what, SLATE, size=12, dy=-12)
    now = (20.6, 0.6)
    s.box(now[0], now[1], 0, 1.3, 1.3, 1.5, KEEPER)
    label(s, (now[0], now[1], 1.5), "referenceTime", SAND, size=14, dy=-14)
    s.line((16.8, 2.25, 0.02), (22, 2.25, 0.02), SAND, 4, depth=-10, dash="10 8")
    slab(s, 24.5, -5, 3.4, 3.4, "registry")
    reg = (26.2, -3.3, 1.1)
    s.box(25.65, -3.85, 0, 1.1, 1.1, 1.1, MACHINE)
    slab(s, 27.5, 0.5, 3.4, 3.4, "API server")
    apis = (29.2, 2.2, 1.1)
    s.box(28.65, 1.65, 0, 1.1, 1.1, 1.1, MACHINE)
    arrow(s, reg, (21.4, 0.6, 1.2), SKY, label="Date header", bend=-20)
    arrow(s, apis, (21.9, 1.6, 1.0), SKY, label="server time", bend=20)
    badge(s, (now[0], now[1], 1.5), 1, dy=-46)
    badge(s, (16.9, 1.2, 1.2), 2, dy=-66)
    badge(s, (11.9, 1.2, 1.2), 3, dy=-66)
    steps(s, [
        ("One instant per run", "referenceTime is fixed when the run starts. Every age, minAge and freshness check uses it, never the clock mid-run."),
        ("Clocks must agree", "The registry's Date header and each API server must be within 5 minutes, or apply is blocked: ages would be wrong."),
        ("Freshness windows", "Snapshots: maxAge 1h (warning above 6h). Reviewed plans: planMaxAge 24h, at most 7d. Leases: 60 s, renewed every 20 s."),
        ("Reproducible", "The plan records referenceTime; plan --reference-time replays a past plan. apply never accepts it."),
    ])
    header(s, "The clock behind every decision", "One reference time, checked against everyone else's.", "Tides keep time. So does the keeper.")
    return s, "Time", "A log-scale timeline from minus seven days to now: minAge, planMaxAge, the snapshot warning and maxAge, the Lease duration and the clock skew limit, with the run's referenceTime checked against the registry and API server clocks."


SCENES = {
    "decide": decide,
    "fail-closed": failclosed,
    "topology": topology,
    "two-keys": twokeys,
    "lease": lease,
    "indexes": indexes,
    "aks": aks,
    "oci-write": writeoci,
    "clock": clock,
}

if __name__ == "__main__":
    OUT.mkdir(parents=True, exist_ok=True)
    for name in sys.argv[1:] or SCENES:
        s, title, desc = fitted(SCENES[name])
        (OUT / f"{name}.svg").write_text(s.svg(title, desc))
        print(f"docs/assets/illustrations/{name}.svg")
