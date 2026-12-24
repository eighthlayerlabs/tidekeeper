"""Build tidekeeper's isometric diagrams: static SVGs and animation frames.

    python3 docs/illustrations/build.py [scene...]             static SVGs
    python3 docs/illustrations/build.py --frames DIR [scene...] SVG frames per scene

`make illustrations` renders the frames into GIFs (hack/illustrations.sh).
Every scene is code: labels are exact, colours are the brand's, and the
numbered steps animate in order. Style: docs/illustrations/README.md.
"""

import pathlib
import sys

sys.path.insert(0, str(pathlib.Path(__file__).parent))
import iso  # noqa: E402
from iso import (  # noqa: E402
    ARTIFACT, CLOUD, CUBE, FOAM, KEEPER, MACHINE, MONO, POD, SAND, SKY, SLATE, VIOLET,
    arrow, badge, fog, gauge, ghost, header, label, mover, pulse, slab, status, steps, washed,
)

OUT = pathlib.Path(__file__).resolve().parents[2] / "docs" / "assets" / "illustrations"
W, H = 1600, 1000
FIT_BOX = (40, 150, 1030, 930)  # where the world goes, left of the steps panel
FPS = 12
_layout = {"unit": 44.0, "origin": (0.0, 0.0)}


def scene():
    s = iso.Scene(W, H, origin=_layout["origin"], unit=_layout["unit"])
    iso.background(s)
    return s


def fitted(fn):
    """Build a scene twice: measure it, then draw it scaled into FIT_BOX.
    Geometry scales; text keeps its size."""
    _layout.update(unit=44.0, origin=(0.0, 0.0))
    bx0, by0, bx1, by1 = fn()[0].bounds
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
    x, y, _ = at(h, v)
    slab(s, x - w / 2, y - d / 2, w, d, name, sub=sub, depth=depth)


def place_box(s, h, v, size, colors, z=0.0, height=None, depth=None):
    """A box centred at screen position (h, v); returns its crown (highest point)."""
    x, y, _ = at(h, v)
    hh = height if height is not None else size
    s.box(x - size / 2, y - size / 2, z, size, size, hh, colors, depth=depth)
    return (x - size / 2, y - size / 2, z + hh)


def place_washed(s, h, v, size, z=0.0):
    x, y, _ = at(h, v)
    washed(s, x - size / 2, y - size / 2, z, size)
    return (x - size / 2, y - size / 2, z + size)


def tide_line(s, a, b):
    s.line(a, b, SAND, 4, depth=-20, dash="14 10")


# -- scenes ---------------------------------------------------------------

def decide():
    s = scene()
    slab(s, 0, 0, 16, 5, "registry · demo/web")
    tide_line(s, (9.6, 0, 0.01), (9.6, 5, 0.01))
    for x in (0.6, 3.4, 6.2):
        s.box(x, 1.6, 0, 1.3, 1.3, 1.3, CUBE)
    names = [(1.25, "v1.0.0 · 120d"), (4.05, "release-1 · 40d"), (6.85, "<untagged> · 2d"), (11.05, "v1.1.0 · 60d"), (13.85, "main-100 · 90d")]
    for x, n in names:
        label(s, (x, 1.6, 2.3), n, FOAM, dy=-6)
    slab(s, 0, 8.5, 4.5, 3.2, "cluster prod-eu")
    s.box(1.6, 9.6, 0, 1.0, 1.0, 0.8, POD)
    label(s, (2.1, 10.6, 0.0), "shop/web", SKY, dy=34)
    status(s, (1.25, 1.6, 2.3), [(1, "delete? older than 30d", SLATE), (2, "kept · in use", SAND)], dy=-24)
    status(s, (4.05, 1.6, 2.3), [(1, "kept · keep: release-*", SKY)], dy=-24)
    status(s, (6.85, 1.6, 2.3), [(1, "delete? untagged", SLATE), (3, "kept · minAge 7d", SAND)], dy=-24)
    status(s, (11.05, 1.6, 2.3), [(1, "delete? older than 30d", SLATE), (4, "deleted", SLATE)], dy=-24)
    status(s, (13.85, 1.6, 2.3), [(1, "delete? older than 30d", SLATE), (4, "deleted", SLATE)], dy=-24)
    with s.step(1):
        badge(s, (4.05, 1.6, 2.3), 1, dy=-56)
    with s.step(2):
        arrow(s, (2.1, 9.6, 0.8), (1.25, 2.9, 0.2), SKY, label="runs v1.0.0", bend=-30)
        badge(s, (1.25, 1.6, 2.3), 2, dy=-56)
    with s.step(3):
        badge(s, (6.85, 1.6, 2.3), 3, dy=-56)
    with s.step(4):
        washed(s, 10.4, 1.6, 0, 1.3)
        washed(s, 13.2, 1.6, 0, 1.3)
        badge(s, (12.45, 1.6, 2.3), 4, dy=-84)
    steps(s, [
        ("Rules vote", "delete: olderThanDays 30 and delete: untagged propose; keep: tagPrefix release- keeps release-1. Any keep wins."),
        ("Protections veto", "In use, unknown usage, protected references, locked images: never removed. prod-eu runs v1.0.0, so it stays."),
        ("Safeguards limit", "minAge 7d: the two-day-old untagged image is too young to go, whatever the rules say."),
        ("Below the line", "Only what every step let through is deleted: v1.1.0 and main-100."),
    ])
    header(s, "How tidekeeper decides", "Rules vote, protections veto, safeguards limit.", "Old is a reason. In use is a veto.")
    return s, "How tidekeeper decides", "Five images in a registry. Rules propose deleting four; v1.0.0 is kept because a workload in prod-eu runs it, the untagged two-day-old image by minAge; v1.1.0 and main-100 are deleted."


def failclosed():
    s = scene()
    slab(s, 0, 0, 13, 5, "registry")
    tide_line(s, (8.2, 0, 0.01), (8.2, 5, 0.01))
    for x in (0.6, 2.8, 5.2, 9.0, 11.0):
        s.box(x, 1.6, 0, 1.3, 1.3, 1.3, CUBE)
    status(s, (10.65, 1.6, 2.3), [(0, "old, unused by prod-eu: delete?", SLATE), (3, "kept · unknown-usage", SAND)], dy=-6, dx=30)
    slab(s, 0, 8.5, 4.5, 3.2, "cluster prod-eu")
    s.box(1.6, 9.6, 0, 1.0, 1.0, 0.8, POD)
    slab(s, 7.5, 8.5, 4.5, 3.2, "cluster prod-us")
    s.box(9.1, 9.6, 0, 1.0, 1.0, 0.8, POD)
    with s.step(1):
        arrow(s, (2.1, 9.6, 0.8), (1.25, 2.9, 0.2), SKY, label="answers", bend=-30)
        badge(s, (2.1, 10.1, 1.0), 1, dy=-40)
    with s.step(2):
        fog(s, (9.6, 10.1, 0.6), 150, 70)
        arrow(s, (9.6, 9.4, 0.8), (9.65, 2.9, 0.2), SLATE, dash="6 8", label="no answer", bend=20)
        badge(s, (9.6, 10.1, 1.0), 2, dy=-80)
    with s.step(3):
        badge(s, (10.65, 1.6, 2.3), 3, dy=-44, dx=30)
        pulse(s, (10.0, 2.6, 1.3))
    with s.step(4):
        s.box(12.6, 8.3, 0, 0.9, 0.9, 0.9, KEEPER)
        label(s, (12.6, 8.3, 0.9), "lastSnapshot", SAND, dy=-12)
        arrow(s, (12.8, 8.2, 0.6), (11.6, 2.9, 0.3), SAND, dash="6 6", label="fresh? then reuse", bend=-20)
        badge(s, (12.6, 8.3, 0.9), 4, dy=-40)
    steps(s, [
        ("Every consumer answers", "Preflight checks each cluster and snapshot: network, TLS, identity, RBAC and freshness."),
        ("Silence is not 'unused'", "prod-us cannot be read. Its usage is unknown, not empty."),
        ("Nothing leaves", "Images it could be running become unknown-usage, and apply is blocked for the registry. The tide waits."),
        ("Explicit exceptions only", "A fresh lastSnapshot of that cluster (within maxAge), or acknowledgeUnmonitoredClusters with a written reason."),
    ])
    header(s, "When a cluster does not answer", "tidekeeper fails closed: unknown usage protects.", "Fog is not an empty sea.")
    return s, "Fail closed", "Cluster prod-eu answers; cluster prod-us is in fog and does not. Images that would have been deleted are kept as unknown-usage, unless a fresh last snapshot of prod-us exists."


def topology():
    s = scene()
    place_slab(s, 0, 0, 9, 4, "registry")
    for hh in (-2.2, -0.6, 1.0):
        place_box(s, hh, -0.2, 1.1, CUBE)
    place_slab(s, -7, 5, 4, 4, "pull · cleaner")
    cleaner = place_box(s, -7, 5, 1.2, KEEPER)
    label(s, cleaner, "tidekeeper plan", SAND, dy=-4, dx=-86)
    place_slab(s, -7, 12, 4, 4, "cluster staging")
    api = place_box(s, -7, 12, 1.1, MACHINE)
    label(s, api, "API server", FOAM, dy=-4, dx=-62)
    place_slab(s, 6, 9, 4.5, 4.5, "cluster prod-eu", sub="private API server")
    collector = place_box(s, 6, 9, 1.2, KEEPER)
    label(s, collector, "collect (CronJob)", SAND, dy=-4, dx=104)
    s.text(s.p(*at(-7, 1.6, 2.6)), "PULL", 15, SKY, 800, "middle", MONO)
    s.text(s.p(*at(6, 5.6, 2.6)), "PUSH", 15, SAND, 800, "middle", MONO)
    with s.step(1):
        arrow(s, at(-7, 11.2, 1.1), at(-7, 6.2, 0.4), SKY, label="read workloads")
        badge(s, cleaner, 1, dy=-48)
    with s.step(1.5):
        arrow(s, at(-6.2, 4.6, 1.2), at(-2.6, 0.4, 0.8), SKY, label="list, plan", bend=-30)
    with s.step(2):
        arrow(s, at(5.6, 8.0, 1.0), at(2.8, 1.0, 0.6), SAND, label="publish OCI artifact", bend=-20)
        badge(s, collector, 2, dy=-48)
        mover(s, [(2.0, at(6, 9, 1.3)), (2.7, at(2.6, 0.2, 0.0))], size=0.9, height=0.9, until=2.75)
    with s.step(2.75):
        note = place_box(s, 2.6, 0.2, 0.9, KEEPER)
        label(s, note, "usage:prod-eu", SAND, dy=-12)
    with s.step(3):
        arrow(s, at(2.0, 0.8, 0.4), at(-6.2, 5.6, 0.6), SAND, label="snapshot.oci", bend=40, label_at=0.6)
        badge(s, note, 3, dy=-46)
    with s.step(4):
        badge(s, at(0, 0, 0), 4, dy=-150)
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
    gate = place_box(s, -2, 2, 1.6, MACHINE, height=2.0)
    place_slab(s, 6, 0, 6, 4, "registry")
    kept = place_box(s, 4.2, -0.4, 1.1, CUBE)
    label(s, kept, "main-101", FOAM, size=12, dy=-12, dx=-40)
    place_slab(s, 1.5, 8, 4, 4, "cluster prod-eu")
    place_box(s, 1.5, 8, 1.0, POD, height=0.8)
    with s.step(1):
        for hh, vv in ((-9.9, -3.4), (-8.1, -3.4), (-9, -1.6)):
            x, y, _ = at(hh, vv)
            ghost(s, x - 0.45, y - 0.45, 0, 0.9)
        label(s, at(-9, -5, 1.0), "deletes v1.1.0 · main-100 · main-101", SLATE, size=12, dy=-12)
        badge(s, at(-9, -5, 1.0), 1, dy=-44)
        arrow(s, at(-7.6, -2.4, 0.4), at(-3.0, 1.4, 1.0), SKY, bend=-10)
    with s.step(2):
        k1 = place_box(s, -2.5, 1.6, 0.5, KEEPER, z=2.0)
        k2 = place_box(s, -1.5, 2.4, 0.5, KEEPER, z=2.0)
        label(s, k1, "dryRun: false", SAND, dy=-12, dx=-56)
        label(s, k2, "--apply", SAND, dy=-10, dx=50)
        badge(s, gate, 2, dy=-90)
    with s.step(2.6):
        arrow(s, at(1.9, 7.2, 0.8), at(4.0, 0.9, 0.3), SKY, label="rolled back: runs main-101", bend=20)
    with s.step(3):
        for hh in (-9.9, -8.1):
            x, y, _ = at(hh, 6.6)
            ghost(s, x - 0.45, y - 0.45, 0, 0.9)
        label(s, at(-9, 5, 1.0), "deletes v1.1.0 · main-100", SLATE, size=12, dy=-12)
        badge(s, at(-9, 5, 1.0), 3, dy=-44)
        arrow(s, at(-7.6, 6.4, 0.4), at(-3.0, 2.8, 1.0), SKY, bend=10)
    status(s, at(4.2, -0.4, 1.1), [(4, "skipped-changed", SAND)], dy=-30, dx=70)
    with s.step(4):
        arrow(s, at(-1.0, 2.0, 1.6), at(6.6, 0.8, 0.8), SAND, label="delete, one by one", bend=-40)
        badge(s, kept, 4, dy=-62)
    with s.step(4.5):
        place_washed(s, 6.2, 0.2, 1.1)
    with s.step(5):
        place_washed(s, 8.0, 0.2, 1.1)
        badge(s, at(7, 0.2, 1.2), 5, dy=-60)
    steps(s, [
        ("Plan, then review", "plan --output-file plan.json; a person reads it. Nothing is deleted by planning."),
        ("Two keys", "dryRun: false in the policy and --apply in the deployment. Missing either: nothing is deleted, and the report says which."),
        ("A fresh plan", "apply plans again with today's inventory and usage. Meanwhile prod-eu rolled back to main-101."),
        ("Only the overlap", "Deleted only if both plans delete it with the same tags. main-101 is in use again: skipped."),
        ("Revalidate, then act", "Tags resolved again right before each action; untags, then indexes, then manifests, one at a time."),
    ])
    header(s, "Applying a plan", "Approval can only narrow what is deleted, never widen it.", "One key is a suggestion. Two keys are a decision.")
    return s, "Two keys", "A reviewed plan and a fresh plan pass a gate with two keys, dryRun false and --apply. Only deletions in both plans reach the registry; main-101, which a cluster started running again, is skipped."


def lease():
    s = scene()
    place_slab(s, 0, -3, 8, 4, "registry")
    place_box(s, -2, -3.2, 1.1, CUBE)
    place_slab(s, 0, 6, 12, 5, "namespace tidekeeper")
    a = place_box(s, -3.6, 5.2, 1.2, KEEPER)
    b = place_box(s, 3.6, 5.2, 1.2, KEEPER)
    label(s, a, "run A", SAND, dy=-12)
    label(s, b, "run B", SAND, dy=-12)
    with s.step(1):
        lz = place_box(s, 0, 7.4, 1.0, MACHINE, height=0.5)
        label(s, at(0, 7.4, 0), "Lease tidekeeper-73b226d02e", FOAM, size=12, dy=46)
        badge(s, lz, 1, dy=-40, dx=-70)
    with s.step(2):
        arrow(s, at(-3.0, 6.0, 0.6), at(-0.8, 7.4, 0.4), SAND, label="holds · renews 20 s", bend=-20, label_at=0.45)
        pulse(s, at(0, 7.4, 0.5))
        arrow(s, at(-3.6, 4.4, 1.2), at(-1.4, -2.2, 0.8), SAND, label="deletes", bend=-30)
        badge(s, a, 2, dy=-48)
    with s.step(2.5):
        place_washed(s, 0, -3.2, 1.1)
    with s.step(2.9):
        place_washed(s, 2, -3.2, 1.1)
    with s.step(3):
        arrow(s, at(3.0, 6.0, 0.6), at(0.8, 7.4, 0.4), SLATE, dash="6 8", label="busy", bend=20)
        badge(s, b, 3, dy=-48)
    status(s, at(3.6, 5.2, 0), [(3, "skipped-locked · exit 90", SLATE)], dy=52)
    status(s, at(-3.6, 5.2, 0), [(4, "if the Lease is lost: stop", SAND), (5, "locally: flock", SKY)], dy=52)
    with s.step(4):
        badge(s, at(-3.6, 5.2, 0), 4, dy=76)
    with s.step(5):
        badge(s, at(-3.6, 5.2, 0), 5, dy=100)
    steps(s, [
        ("One lock per registry", "Named tidekeeper-<hash of provider and endpoint>: the same name for every run of that registry."),
        ("In a pod: a Lease", "Created, or taken over once expired (60 s). Renewed every 20 s while deleting."),
        ("Busy means hands off", "The second run touches nothing: skipped-locked, exit 90 when every registry was busy."),
        ("Lost means stop", "If the Lease cannot be renewed, or another run takes it, no further deletion starts."),
        ("Locally: flock", "The kernel releases it when the process dies, so a crash never leaves a stale lock."),
    ])
    header(s, "One keeper per registry", "Runs of the same registry never delete at the same time.", "One lantern per lighthouse.")
    return s, "Locks and leases", "Two runs of tidekeeper in one namespace; run A holds the registry's Lease, renews it and deletes; run B finds it busy and is skipped."


def indexes():
    s = scene()
    place_slab(s, 0, 0, 12, 12, "registry · demo/api")
    tide_line(s, at(0, -5.4, 0.01), at(0, 5.4, 0.01))
    raft = ("#2c5282", "#234673", "#1c3a61")
    gone = ("#223f63", "#1b3554", "#162c47")
    place_box(s, -3.0, 0, 4.0, raft, height=0.25, depth=-58)
    place_box(s, -3.9, -0.2, 1.2, CUBE, z=0.25)
    place_box(s, -2.1, 0.2, 1.2, CUBE, z=0.25)
    label(s, at(-3.0, -2.4, 0.6), "release-multi (index) · kept by rule", FOAM, size=12, dy=-10)
    label(s, at(-3.9, 0.6, 0.25), "amd64", SKY, size=12, dy=26)
    label(s, at(-2.1, 1.0, 0.25), "arm64", SKY, size=12, dy=26)
    label(s, at(3.0, -2.4, 0.6), "multi-old (index) · 90 days", SLATE, size=12, dy=-10)
    with s.step(1):
        badge(s, at(-3.0, -2.4, 0.6), 1, dy=-44)
    status(s, at(-3.0, 2.2, 0.25), [(2, "children: protected", SKY)], dy=30)
    with s.step(2):
        badge(s, at(-3.0, 2.2, 0.25), 2, dy=56)
    x, y, _ = at(3.0, 0)
    with s.step(3):
        washed(s, x - 2.0, y - 2.0, 0, 4.0, colors=gone, depth=-58, height=0.25)
        badge(s, at(3.0, -2.4, 0.6), 3, dy=-44)
    status(s, at(3.0, 2.2, 0.25), [(3, "1st the index", SAND), (3.5, "2nd its children", SAND)], dy=30)
    with s.step(3.45):
        x, y, _ = at(2.1, -0.2)
        washed(s, x - 0.6, y - 0.6, 0.25, 1.2)
    with s.step(3.6):
        x, y, _ = at(3.9, 0.2)
        washed(s, x - 0.6, y - 0.6, 0.25, 1.2)
    steps(s, [
        ("An index points to children", "A multi-arch image is an index plus one manifest per platform, usually untagged."),
        ("A kept index keeps its children", "Untagged and old, they are still protected: 'child of kept index'."),
        ("Index first", "When an index goes, apply deletes it before its children, so no pullable index ever points to a missing manifest."),
    ])
    header(s, "Multi-arch images", "Children follow their index.", "A kept index keeps its crew.")
    return s, "Multi-arch indexes", "A kept index protects its amd64 and arm64 children. An old index beyond the tide line is deleted first, then its children."


def referrers():
    s = scene()
    place_slab(s, 0, 0, 12, 12, "registry · demo/api")
    tide_line(s, at(0, -5.4, 0.01), at(0, 5.4, 0.01))
    sheet = 0.18
    # Kept image (left) with its signature and SBOM.
    kept = place_box(s, -3.0, -0.6, 1.6, CUBE)
    label(s, at(-3.0, -2.6, 1.6), "v2 · in use", FOAM, size=12, dy=-10)
    with s.step(1):
        badge(s, at(-3.0, -2.6, 1.6), 1, dy=-40)
        for h, v, name in ((-4.0, 1.6, "signature"), (-2.0, 1.6, "SBOM")):
            place_box(s, h, v, 1.1, ARTIFACT, height=sheet)
            label(s, at(h, v + 0.9, sheet), name, SKY, size=11, dy=22)
            arrow(s, at(h, v - 0.4, sheet), at(-3.0 + (h + 3.0) * 0.3, 0.0, 0.8), SKY, width=2, dash="4 5")
    status(s, at(-3.0, 3.6, sheet), [(2, "referrers: protected", SKY)], dy=24)
    with s.step(2):
        badge(s, at(-3.0, 3.6, sheet), 2, dy=50)
    # Old image (right): deleted first, then its referrers.
    label(s, at(3.0, -2.6, 1.6), "v1 · 200 days", SLATE, size=12, dy=-10)
    for h, v, name in ((2.0, 1.6, "signature"), (4.0, 1.6, "SBOM")):
        label(s, at(h, v + 0.9, sheet), name, SLATE, size=11, dy=22)
        arrow(s, at(h, v - 0.4, sheet), at(3.0 + (h - 3.0) * 0.3, 0.0, 0.8), SLATE, width=2, dash="4 5")
    x, y, _ = at(3.0, -0.6)
    with s.step(3):
        washed(s, x - 0.8, y - 0.8, 0, 1.6)
        badge(s, at(3.0, -2.6, 1.6), 3, dy=-40)
    status(s, at(3.0, 3.6, sheet), [(3, "1st the image", SAND), (3.5, "then, once it is gone, its referrers", SAND)], dy=24)
    for k, (h, v) in ((3.45, (2.0, 1.6)), (3.6, (4.0, 1.6))):
        with s.step(k):
            x, y, _ = at(h, v)
            washed(s, x - 0.55, y - 0.55, 0, 1.1, colors=ARTIFACT, height=sheet)
    steps(s, [
        ("Referrers point to an image", "Signatures, SBOMs and attestations name a subject. tidekeeper lists them through the referrers API, or the sha256-<digest> tag schema."),
        ("A kept image keeps them", "Whatever selected them, they stay: 'referrer of kept'. An admission policy that needs the signature keeps working."),
        ("With orphanReferrers, they follow it", "apply deletes the image first, then each referrer, after checking that its subject is gone."),
    ])
    header(s, "Signatures and SBOMs", "Referrers follow their image.", "No orphan papers on the beach.")
    return s, "Referrers", "A kept image keeps its signature and SBOM. An old image beyond the tide line is deleted first; with orphanReferrers its signature and SBOM follow once it is gone."


def aks():
    s = scene()
    place_slab(s, -5, 2, 8, 8, "AKS cluster")
    api = place_box(s, -8.2, -0.6, 1.5, MACHINE)
    place_box(s, -3.6, 3.4, 1.4, KEEPER)
    label(s, api, "API server", FOAM, dy=-12)
    label(s, at(-3.6, 3.4, 0), "tidekeeper pod", SAND, dy=48)
    label(s, at(-3.6, 3.4, 0), "ServiceAccount tidekeeper", SLATE, size=12, dy=66)
    entra = place_box(s, 5, -5, 1.8, CLOUD)
    label(s, entra, "Microsoft Entra ID", "#ddd6fe", dy=-12)
    place_slab(s, 6, 6, 7, 5, "Azure Container Registry")
    for hh in (4.4, 6.0, 7.6):
        place_box(s, hh, 5.6, 1.1, CUBE)
    with s.step(1):
        arrow(s, at(-4.4, 3.0, 0.8), at(-7.4, 0.1, 1.0), SKY, label="list workloads", bend=30, label_at=0.55)
        badge(s, api, 1, dy=-46)
    with s.step(2):
        arrow(s, at(-2.9, 2.6, 1.4), at(4.2, -4.4, 1.2), VIOLET, label="federated token", bend=-40)
        mover(s, [(2.0, at(-3.0, 2.8, 1.6)), (2.55, at(4.4, -4.6, 1.4))], size=0.5, height=0.5, colors=CLOUD, until=2.56)
        badge(s, entra, 2, dy=-48)
    with s.step(2.55):
        arrow(s, at(4.6, -4.0, 0.6), at(-2.6, 3.0, 0.9), VIOLET, label="Entra token", bend=-30)
        mover(s, [(2.55, at(4.6, -4.0, 0.8)), (3.0, at(-2.8, 3.2, 1.0))], size=0.5, height=0.5, colors=CLOUD, until=3.01)
    with s.step(3):
        arrow(s, at(-2.6, 3.8, 0.9), at(4.0, 5.4, 0.8), SAND, label="exchange → ACR token", bend=-20)
        badge(s, at(0.7, 4.6, 0.9), 3, dy=-40)
    with s.step(4):
        arrow(s, at(4.0, 6.8, 0.3), at(-2.8, 4.2, 0.4), SAND, label="list · revalidate · delete", bend=-25)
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
    with s.step(1):
        arrow(s, at(-7.2, 2.8, 0.8), at(-1.8, 3.2, 0.8), SAND, label="HEAD, then PUT blobs", bend=-30)
        mover(s, [(1.0, at(-8, 3, 1.2)), (1.6, at(-1, 3.6, 0.0))], size=1.3, height=1.3, until=1.65)
    with s.step(1.65):
        layer = place_box(s, -1, 3.6, 1.3, KEEPER)
        label(s, layer, "layer: snapshot JSON", SAND, size=12, dy=-12)
        badge(s, layer, 1, dy=-48)
    with s.step(1.9):
        cfg = place_box(s, 0.6, 4.6, 0.6, MACHINE)
        label(s, cfg, "config: {}", SLATE, size=12, dy=-10)
    with s.step(2):
        man = place_box(s, 4.2, 2.2, 2.4, ("#e0f2fe", "#bae6fd", "#7dd3fc"), height=0.3)
        label(s, man, "manifest · artifactType", FOAM, size=12, dy=-14)
        arrow(s, at(-0.4, 3.4, 1.0), at(3.2, 2.2, 0.3), SKY, bend=-10)
        arrow(s, at(0.9, 4.4, 0.5), at(3.6, 3.0, 0.2), SKY, bend=10)
        badge(s, man, 2, dy=-52)
    with s.step(3):
        tag = place_box(s, 7.6, 0.2, 0.7, KEEPER, height=0.5)
        label(s, tag, "tag prod-eu", SAND, size=12, dy=-12)
        arrow(s, at(7.2, 0.4, 0.4), at(5.4, 1.4, 0.3), SAND, bend=10)
        badge(s, tag, 3, dy=-44)
    with s.step(4):
        rd = place_box(s, 9.5, 5.5, 1.0, KEEPER)
        label(s, rd, "cleaner", SAND, size=12, dy=-12)
        arrow(s, at(8.8, 5.0, 0.6), at(5.2, 2.8, 0.3), SKY, label="type · ≤ 64 MiB · digest", bend=20)
        badge(s, rd, 4, dy=-44)
    steps(s, [
        ("Blobs first", "The snapshot JSON as the only layer, of media type application/vnd.tidekeeper.usage.snapshot.v1+json, and the empty config {}. Blobs already there are not uploaded again."),
        ("Then the manifest", "An OCI image manifest whose artifactType is the snapshot type, pointing to both blobs by digest."),
        ("One tag per cluster", "prod-eu, prod-us... each collector rewrites only its own tag, so collectors never need a lock."),
        ("Read with suspicion", "Readers check the type, cap the size at 64 MiB and verify the digest. Rules never evaluate these artifacts."),
    ])
    header(s, "Writing to an OCI registry", "How collect stores usage as an OCI artifact.", "Leave a note, not a mess.")
    return s, "OCI artifact", "collect pushes the snapshot layer and an empty config as blobs, then a manifest with the snapshot artifactType, tagged with the cluster name; the cleaner verifies it when reading."


def clock():
    s = scene()
    slab(s, 0, 0, 22, 2.4, "time · log scale")
    marks = [(1.0, "−7d", "minAge"), (5.0, "−24h", "planMaxAge"), (8.6, "−6h", "maxAge warning"),
             (11.8, "−1h", "snapshot maxAge"), (14.6, "−60 s", "Lease"), (16.8, "±5 min", "skew limit")]
    now = (20.6, 0.6)
    with s.step(1):
        s.box(now[0], now[1], 0, 1.3, 1.3, 1.5, KEEPER)
        label(s, (now[0], now[1], 1.5), "referenceTime", SAND, size=14, dy=-14)
        pulse(s, (now[0] + 0.65, now[1] + 0.65, 1.5), period=1.0)
        badge(s, (now[0], now[1], 1.5), 1, dy=-46)
    slab(s, 24.5, -5, 3.4, 3.4, "registry")
    s.box(25.65, -3.85, 0, 1.1, 1.1, 1.1, MACHINE)
    slab(s, 27.5, 0.5, 3.4, 3.4, "API server")
    s.box(28.65, 1.65, 0, 1.1, 1.1, 1.1, MACHINE)
    with s.step(2):
        s.line((16.8, 2.25, 0.02), (22, 2.25, 0.02), SAND, 4, depth=-10, dash="10 8")
        arrow(s, (26.2, -3.3, 1.1), (21.4, 0.6, 1.2), SKY, label="Date header", bend=-20)
        arrow(s, (29.2, 2.2, 1.1), (21.9, 1.6, 1.0), SKY, label="server time", bend=20)
    for i, (x, t, what) in enumerate(marks):
        with s.step(3 + i * 0.12 if i < 5 else 2):
            s.box(x, 0.9, 0, 0.22, 0.6, 1.1, MACHINE)
            label(s, (x + 0.1, 1.2, 1.2), t, FOAM, size=14, dy=-30)
            label(s, (x + 0.1, 1.2, 1.2), what, SLATE, size=12, dy=-12)
    with s.step(2):
        badge(s, (16.9, 1.2, 1.2), 2, dy=-66)
    with s.step(3):
        badge(s, (11.9, 1.2, 1.2), 3, dy=-66)
    status(s, (now[0] + 1.3, now[1] + 1.3, 0), [(4, "plan --reference-time replays it", SKY)], dy=66, dx=-90)
    with s.step(4):
        badge(s, (now[0] + 1.3, now[1] + 1.3, 0), 4, dy=94, dx=-90)
    steps(s, [
        ("One instant per run", "referenceTime is fixed when the run starts. Every age, minAge and freshness check uses it, never the clock mid-run."),
        ("Clocks must agree", "The registry's Date header and each API server must be within 5 minutes, or apply is blocked: ages would be wrong."),
        ("Freshness windows", "Snapshots: maxAge 1h (warning above 6h). Reviewed plans: planMaxAge 24h, at most 7d. Leases: 60 s, renewed every 20 s."),
        ("Reproducible", "The plan records referenceTime; plan --reference-time replays a past plan. apply never accepts it."),
    ])
    header(s, "The clock behind every decision", "One reference time, checked against everyone else's.", "Tides keep time. So does the keeper.")
    return s, "Time", "A log-scale timeline from minus seven days to now: minAge, planMaxAge, the snapshot warning and maxAge, the Lease duration and the clock skew limit, with the run's referenceTime checked against the registry and API server clocks."


def validate():
    s = scene()
    slab(s, -1, -0.5, 24, 4.5, "phases")
    gates = [(2, "1 input"), (4.4, "2 schema"), (6.8, "3 semantics"), (9.2, "4 credentials"), (11.6, "5 coherence"), (15.0, "6 preflight"), (20.0, "7 apply")]
    for x, name in gates:
        s.box(x, -0.3, 0, 0.5, 4.1, 1.5, MACHINE)
        label(s, (x, -0.3, 1.5), name, FOAM, size=12, dy=-14)
    s.line((13.3, -0.5, 0.02), (13.3, 4.0, 0.02), SKY, 3, depth=-10, dash="8 8")
    label(s, (13.3, -0.5, 0), "network from here", SKY, size=12, dy=-10)
    s.box(17.2, 0.6, 0, 1.4, 1.4, 0.4, ("#e0f2fe", "#bae6fd", "#7dd3fc"))
    label(s, (17.2, 0.6, 0.4), "plan", FOAM, dy=-12)
    slab(s, 23.5, -0.5, 3.5, 4.5, "registry")
    s.box(24.6, 0.9, 0, 1.2, 1.2, 1.2, CUBE)
    with s.step(1):
        mover(s, [(1.0, (0.2, 0.8, 0.0)), (1.5, (3.6, 0.8, 0.0))], size=0.9, height=0.3, colors=("#e0f2fe", "#bae6fd", "#7dd3fc"), label_text="typo.yaml", label_color=FOAM)
        mover(s, [(1.0, (0.2, 2.6, 0.0)), (1.95, (12.4, 2.6, 0.0)), (2.0, (12.4, 2.6, 0.0)), (2.8, (16.0, 2.6, 0.0)),
                  (3.0, (16.0, 2.6, 0.0)), (3.5, (17.9, 1.3, 0.4)), (4.0, (17.9, 1.3, 0.4)), (4.8, (24.0, 2.6, 0.0))],
              size=0.9, height=0.3, colors=KEEPER, label_text="tidekeeper.yaml")
        badge(s, (4.4, -0.3, 1.5), 1, dy=-44)
    status(s, (3.15, 0.35, 0.3), [(1.5, "exit 20", SAND)], dy=-30)
    with s.step(2):
        badge(s, (15.0, -0.3, 1.5), 2, dy=-44)
    with s.step(3):
        badge(s, (17.2, 0.6, 0.4), 3, dy=-44)
    with s.step(4):
        badge(s, (20.0, -0.3, 1.5), 4, dy=-44)
    steps(s, [
        ("Offline gates", "Phases 1-5 need no network: input, schema, semantics, credentials (presence only) and run coherence. typo.yaml stops at the schema: exit 20."),
        ("Preflight", "Phase 6 touches the network without changing anything: registries, clusters, snapshot freshness, clock skew."),
        ("The plan", "Every manifest gets a decision and a reason. plan never deletes."),
        ("Last gate", "Phase 7, only for apply: the reviewed plan, both keys, the registry lock. Then deletions, one by one."),
    ])
    header(s, "Gates before any deletion", "Each phase can stop a run; the exit code names it.", "Every gate is a chance to say no.")
    return s, "Validation phases", "Two configuration files travel through seven gates. typo.yaml stops at the schema gate with exit 20; tidekeeper.yaml passes the offline gates, preflight and the plan, then the apply gate to reach the registry."


def usage():
    s = scene()
    place_slab(s, -4, 2, 11, 9, "cluster prod-eu")
    kinds = [(-7.5, -0.4, "Deployment · replicas 0"), (-5.0, -1.6, "ReplicaSet · old revision"), (-2.5, -0.4, "StatefulSet"),
             (-7.5, 3.0, "CronJob · suspended"), (-5.0, 1.8, "Pod · init container")]
    col = place_box(s, -2.0, 4.6, 1.3, KEEPER)
    label(s, at(-2.0, 4.6, 0), "collect", SAND, dy=48)
    place_slab(s, 7, 3, 6, 5, "registry")
    for hh in (5.6, 7.2, 8.8):
        place_box(s, hh, 2.6, 1.1, CUBE)
    with s.step(1):
        for hh, vv, n in kinds:
            c = place_box(s, hh, vv, 0.9, POD, height=0.7)
            label(s, c, n, FOAM, size=11, dy=-10)
        badge(s, col, 1, dy=-48)
    with s.step(2):
        crd = place_box(s, -5.0, 5.2, 0.9, ("#a78bfa", "#7c6bd6", "#5f52b0"), height=0.7)
        label(s, crd, "Workflow · extraWorkloadKinds", "#ddd6fe", size=11, dy=-10)
        badge(s, crd, 2, dy=-40)
    with s.step(3):
        place_slab(s, -4, 12, 5, 3.4, "namespace apps", sub="release Secrets")
        h = place_box(s, -4, 12, 0.9, KEEPER)
        label(s, h, "collect --source helm", SAND, size=11, dy=-10)
        arrow(s, at(-3.6, 11.4, 0.6), at(6.0, 4.0, 0.4), SAND, dash="6 6", label="rollback targets", bend=30)
        badge(s, h, 3, dy=-40)
    with s.step(4):
        place_slab(s, 5, 10, 3.4, 3.4, "node")
        n = place_box(s, 5, 10, 0.9, ("#475569", "#334155", "#1e293b"), height=0.6)
        label(s, n, "image cache · not usage", SLATE, size=11, dy=-10)
        arrow(s, at(-1.2, 4.2, 0.8), at(5.0, 2.8, 0.6), SKY, label="by digest", bend=-20)
        badge(s, at(7, 2.6, 1.1), 4, dy=-46)
    steps(s, [
        ("Every workload template", "Pods (init and ephemeral containers too), Deployments even scaled to zero, ReplicaSets kept for rollback, StatefulSets, DaemonSets, Jobs, CronJobs even suspended."),
        ("Your own kinds", "extraWorkloadKinds reads custom resources by pod-spec or image paths. An object where the paths find no image fails the collection."),
        ("Helm history, opt-in", "collect --source helm, with its own identity allowed to read release Secrets, protects images of stored revisions: rollback targets."),
        ("By digest", "Tags are resolved to digests and matched by registry and repository. Node image caches are not usage."),
    ])
    header(s, "What counts as usage", "Everything a workload could start, not only what runs now.", "If a workload can start it, it is in use.")
    return s, "Usage", "A collector reads workload templates (Deployments scaled to zero, old ReplicaSets, suspended CronJobs, pods), custom resources and optionally Helm release history, and protects their images in the registry by digest. Node image caches do not count."


def tags():
    s = scene()
    place_slab(s, -6, 2, 6, 8, "cluster prod-eu")
    dep = place_box(s, -6.6, 0.4, 1.0, POD, height=0.8)
    label(s, dep, "Deployment web · image: web:stable", FOAM, size=11, dy=-10)
    pod = place_box(s, -5.2, 3.8, 1.0, POD, height=0.8)
    label(s, pod, "Pod web-7f9 (running)", FOAM, size=11, dy=-10)
    col = place_box(s, -4.4, 5.0, 1.1, KEEPER)
    label(s, at(-4.4, 5.0, 0), "collect", SAND, dy=44)
    place_slab(s, 5, 0, 8, 4, "registry · web")
    a = place_box(s, 3.2, -0.3, 1.2, CUBE)
    b = place_box(s, 6.6, 0.3, 1.2, CUBE)
    label(s, at(3.2, -0.3, 0), "sha256:a1…", SLATE, size=11, dy=30)
    label(s, at(6.6, 0.3, 0), "sha256:b2…", SLATE, size=11, dy=30)
    place_slab(s, 5, 7, 5, 3.5, "registry · api")
    place_box(s, 5, 7, 1.1, CUBE)
    with s.step(1):
        badge(s, dep, 1, dy=-36)
    with s.step(2):
        mover(s, [(2.0, (a[0] + 0.3, a[1] + 0.3, a[2] + 0.3)), (2.8, (b[0] + 0.3, b[1] + 0.3, b[2] + 0.3))], size=0.6, height=0.3, label_text="stable")
        badge(s, b, 2, dy=-70)
    status(s, at(6.6, 0.3, 0), [(3, "in use · resolved tag", SAND)], dy=48)
    with s.step(3):
        arrow(s, at(-3.8, 4.4, 1.0), at(6.0, 0.9, 1.0), SKY, label="HEAD manifests/stable", bend=-40, label_at=0.3)
        badge(s, col, 3, dy=-20, dx=46)
    status(s, at(3.2, -0.3, 0), [(4, "in use · imageID", SAND)], dy=48)
    with s.step(4):
        arrow(s, at(-4.6, 3.6, 0.8), at(2.6, -0.2, 0.8), SKY, label="status.imageID", bend=-20, label_at=0.62)
        badge(s, pod, 4, dy=-36, dx=-60)
    status(s, at(5, 7, 0), [(5, "api:ghost unresolvable: repository blocked", SAND)], dy=40)
    with s.step(5):
        fog(s, at(5, 7, 0.6), 110, 50)
        badge(s, at(5, 7, 1.1), 5, dy=-60)
    steps(s, [
        ("Workloads name tags", "Templates say web:stable; a tag can be re-pointed at any time."),
        ("Tags move", "Someone pushes web:stable again: the tag now points to a new digest."),
        ("Resolved when collected", "The collector asks the registry what each tag points to now and records the digest."),
        ("Running pods pin digests", "A pod's status.imageID is the digest it actually pulled, so the old digest it still runs stays protected too."),
        ("Unknown tag, blocked repository", "A tag that cannot be resolved protects every image of its repository: unknown-usage."),
    ])
    header(s, "Tags move. Digests do not.", "Usage is matched by digest, resolved at collection time.", "A tag is a promise. A digest is a fact.")
    return s, "Tags and digests", "A Deployment names web:stable; the tag moves from digest a1 to b2. The collector resolves the tag to b2 and reads a1 from a running pod's imageID, so both are protected; an unresolvable tag blocks its whole repository."


def signals():
    s = scene()
    slab(s, 0, 0, 14, 4, "registry")
    run = (-3.4, 6.2, 1.3)
    s.box(-4.0, 5.6, 0, 1.3, 1.3, 1.3, KEEPER)
    label(s, run, "tidekeeper apply", SAND, dy=-12)
    xs = [0.6 + 2.2 * i for i in range(6)]
    for x in xs[4:]:
        s.box(x, 1.4, 0, 1.1, 1.1, 1.1, CUBE)
    with s.step(1):
        arrow(s, (-3.0, 5.4, 1.0), (0.8, 2.4, 0.6), SAND, label="one at a time", bend=-30)
        badge(s, run, 1, dy=-48)
    for i, x in enumerate(xs[:3]):
        with s.step(1.25 + i * 0.25):
            washed(s, x, 1.4, 0, 1.1)
    status(s, (xs[3] + 0.55, 2.5, 0), [(2, "in flight", SAND), (3.3, "finished", SLATE)], dy=30)
    with s.step(3.3):
        washed(s, xs[3], 1.4, 0, 1.1)
    status(s, (-3.35, 6.9, 0), [(2, "SIGTERM: no new deletion", SAND), (4, "interrupted: true · exit 91", SAND)], dy=40)
    with s.step(2):
        pulse(s, (-3.35, 6.25, 1.3), period=0.8)
        badge(s, (-3.35, 6.9, 0), 2, dy=66)
    with s.step(3):
        badge(s, (xs[3], 1.4, 1.1), 3, dy=-44)
    status(s, (xs[4] + 1.65, 2.5, 0), [(3.4, "not-run", SLATE)], dy=30)
    with s.step(4):
        badge(s, (-3.35, 6.9, 0), 4, dy=92)
    steps(s, [
        ("One at a time", "Deletions run sequentially per registry, each revalidated just before."),
        ("A signal", "SIGTERM or SIGINT: no new deletion starts."),
        ("Grace", "The request already in flight gets up to 10 seconds to finish. The rest are not-run."),
        ("A clean exit", "The report is written with interrupted: true, the Lease is released, exit 91. The next run simply plans again."),
    ])
    header(s, "Stopping safely", "What happens when the pod is told to stop mid-apply.", "Finish the knot you are tying. Start no new one.")
    return s, "Signals", "apply deletes images one by one; a SIGTERM arrives; the deletion in flight finishes within the grace period, the remaining ones are not run and the run exits with code 91."


def safeguards():
    s = scene()
    slab(s, 0, 0, 17, 4.5, "registry · demo/web · newest → oldest")
    xs = [0.6 + 2.7 * i for i in range(6)]
    ages = ["1d", "2d · untagged", "12d", "40d", "60d", "90d"]
    for x in xs[:4]:
        s.box(x, 1.6, 0, 1.1, 1.1, 1.1, CUBE)
    for x, a in zip(xs, ages):
        label(s, (x + 1.1, 2.7, 0), a, FOAM, size=12, dy=24)

    def st(i, seq):
        status(s, (xs[i], 1.6, 1.1), seq, dy=-24)

    st(1, [(1, "delete? untagged", SLATE), (2, "kept · minAge 7d", SAND)])
    st(3, [(1, "delete? > 30d", SLATE), (3, "kept · minKeep 4", SAND)])
    st(4, [(1, "delete? > 30d", SLATE), (5, "deleted", SLATE)])
    st(5, [(1, "delete? > 30d", SLATE), (5, "deleted", SLATE)])
    with s.step(1):
        badge(s, (xs[3], 1.6, 1.1), 1, dy=-56)
    with s.step(2):
        badge(s, (xs[1], 1.6, 1.1), 2, dy=-56)
    with s.step(3):
        badge(s, (xs[3], 1.6, 1.1), 3, dy=-84)
    gauge(s, (120, 820), [(4, 0), (4.8, 33)], 60, "maxDeletePercent")
    with s.step(4):
        s.text((92, 826), "4", 15, SAND, 800, "middle")
    with s.step(5):
        washed(s, xs[4], 1.6, 0, 1.1)
        washed(s, xs[5], 1.6, 0, 1.1)
        badge(s, (xs[5], 1.6, 1.1), 5, dy=-56)
    steps(s, [
        ("Rules propose", "delete: olderThanDays 30 and delete: untagged mark four images."),
        ("minAge", "Nothing younger than minAge (7d) goes, whatever the rules say; an unknown creation date counts as young."),
        ("minKeep", "The newest deletions are restored until minKeep images remain (here 4)."),
        ("Circuit breakers", "If a plan would delete more than maxDeletePercent of a repository, or maxDeletePerRun in a run, nothing is deleted there at all."),
        ("What is left goes", "Two images out of six: 33 %, under the limit."),
    ])
    header(s, "Safeguards", "Bounds that hold whatever the rules say.", "The tide may come in. It may not take the harbour.")
    return s, "Safeguards", "Six images, newest to oldest. Rules propose four deletions; minAge keeps the two-day-old untagged image, minKeep restores the 40-day-old one, the share of deletions stays under maxDeletePercent, and the two oldest are deleted."


def lastsnapshot():
    s = scene()
    place_slab(s, -7, 4, 5, 5, "cluster prod-eu")
    place_box(s, -7, 4, 1.0, POD, height=0.8)
    store = place_box(s, -1, -1, 1.2, KEEPER)
    label(s, store, "last snapshot", SAND, dy=-12)
    place_slab(s, 6, 3, 6, 4, "registry")
    cube = place_box(s, 6, 3, 1.2, CUBE)
    label(s, cube, "v1.0.0", FOAM, dy=-12)
    status(s, at(6, 3, 0), [(1, "kept · in use", SKY), (2, "kept · in use (reused, warned)", SAND), (3, "kept · unknown-usage", SAND)], dy=48)
    gauge(s, (120, 820), [(1, 0), (2, 0), (2.8, 40), (3, 40), (3.8, 70)], 60, "snapshot age", unit=" min", maximum=90)
    with s.step(1):
        arrow(s, at(-6.4, 3.4, 0.8), at(-1.6, -0.6, 0.6), SKY, label="complete · saved", bend=-20)
        badge(s, store, 1, dy=-48)
    with s.step(2):
        fog(s, at(-7, 4, 0.6), 140, 70)
        arrow(s, at(-0.2, -0.6, 0.8), at(5.2, 2.6, 0.8), SAND, label="reused within maxAge", bend=-20)
        badge(s, at(-7, 4, 1.0), 2, dy=-70)
    status(s, store, [(3, "too old: not reused", SLATE)], dy=-30)
    with s.step(3):
        badge(s, cube, 3, dy=-48)
    steps(s, [
        ("Keep each complete collection", "lastSnapshot (a file or an OCI artifact) stores every complete collection of the cluster."),
        ("Cluster unreachable", "Within maxAge (default 1h) the last snapshot is reused, and the run warns."),
        ("Too old", "Past maxAge it is not reused: usage is unknown and nothing leaves that registry."),
    ])
    header(s, "Reusing the last snapshot", "A short memory for clusters that blink.", "A recent memory beats fog. An old one does not.")
    return s, "Last snapshot reuse", "A cluster's complete collections are stored. When the cluster becomes unreachable, the last snapshot is reused while younger than maxAge; once older, usage is unknown and the image stays as unknown-usage."


def scheduling():
    s = scene()
    slab(s, 0, 0, 20, 3, "time · */15 * * * *")
    ticks = [(1.0, "10:00"), (5.0, "10:15"), (9.0, "10:30"), (13.0, "10:45"), (17.0, "11:00")]
    for x, t in ticks:
        s.box(x, 0.4, 0, 0.2, 0.5, 1.0, MACHINE)
        label(s, (x + 0.1, 0.6, 1.0), t, FOAM, size=13, dy=-12)
    cm = (2.0, 7.0)
    s.box(cm[0], cm[1], 0, 1.4, 1.4, 0.3, ("#e0f2fe", "#bae6fd", "#7dd3fc"))
    label(s, (cm[0], cm[1], 0.3), "ConfigMap tidekeeper.yaml", FOAM, size=12, dy=-12)

    def run_box(x, length, step, text):
        with s.step(step):
            s.box(x, 1.6, 0, length, 0.9, 0.7, KEEPER)
            label(s, (x, 1.6, 0.7), text, SAND, size=12, dy=-10)

    run_box(1.2, 1.6, 1, "run")
    run_box(5.2, 1.6, 1.4, "run")
    with s.step(1):
        badge(s, (1.2, 1.6, 0.7), 1, dy=-30, dx=-36)
    run_box(9.2, 6.4, 2, "a long run (20 min)")
    status(s, (13.1, 0.6, 1.0), [(2.5, "10:45 skipped · logged", SLATE)], dy=-34)
    with s.step(2):
        badge(s, (9.2, 1.6, 0.7), 2, dy=-40)
    with s.step(3):
        arrow(s, (cm[0] + 0.7, cm[1], 0.3), (17.4, 2.5, 0.3), SKY, label="read and validated again", bend=-40)
        badge(s, (cm[0], cm[1], 0.3), 3, dy=-40)
    run_box(17.2, 1.6, 3.3, "run")
    status(s, (17.2, 1.6, 0.7), [(4, "then SIGTERM while waiting: exit 0", SAND)], dy=-72, dx=120)
    with s.step(4):
        badge(s, (17.2, 1.6, 0.7), 4, dy=-98, dx=120)
    steps(s, [
        ("On the cron", "*/15 * * * * in UTC, or with CRON_TZ=Europe/Madrid; across daylight saving a wall time fires once."),
        ("One run at a time", "A run that outlasts the next fire time makes it skip, and the log says so. Runs never overlap or queue."),
        ("Fresh configuration", "Before each run the file is read and validated again: an updated ConfigMap applies without a restart; a broken one skips only that run."),
        ("Stopping", "A signal while waiting exits 0; during a run, the run stops cleanly first (exit 91)."),
    ])
    header(s, "run --schedule", "tidekeeper keeping its own time, for a Deployment or a daemon.", "The tide has a timetable. So does the keeper.")
    return s, "Scheduling", "A timeline every 15 minutes: runs at 10:00 and 10:15, a long run from 10:30 that makes 10:45 skip, a run at 11:00 that reads the configuration again, and a signal while waiting that exits 0."


SCENES = {
    "decide": decide, "fail-closed": failclosed, "safeguards": safeguards, "usage": usage, "tags": tags,
    "indexes": indexes, "validate": validate, "two-keys": twokeys, "lease": lease, "signals": signals,
    "topology": topology, "oci-write": writeoci, "lastsnapshot": lastsnapshot, "aks": aks, "clock": clock,
    "schedule": scheduling, "referrers": referrers,
}


def main(argv):
    frames = None
    if argv[:1] == ["--frames"]:
        frames, argv = pathlib.Path(argv[1]), argv[2:]
    OUT.mkdir(parents=True, exist_ok=True)
    for name in argv or SCENES:
        s, title, desc = fitted(SCENES[name])
        (OUT / f"{name}.svg").write_text(s.svg(title, desc))
        if frames is None:
            print(f"docs/assets/illustrations/{name}.svg")
            continue
        d = frames / name
        d.mkdir(parents=True, exist_ok=True)
        n = int(s.duration() * FPS)
        for i in range(n):
            (d / f"f{i:04d}.svg").write_text(s.svg(title, desc, t=i / FPS))
        print(f"{d} {n} frames")


if __name__ == "__main__":
    main(sys.argv[1:])
