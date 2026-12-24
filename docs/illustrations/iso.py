"""A tiny isometric SVG engine for tidekeeper's diagrams (stdlib only).

World coordinates: x runs to the lower right, y to the lower left, z up.
Shapes are painted far to near (by depth). Every element may depend on time:
elements drawn inside `with scene.step(k):` appear when step k starts, so a
scene renders as an animation (frames) or as its final, static state.
Colours come from docs/assets/BRIEF.md; style in docs/illustrations/README.md.
"""

import math
import textwrap
from contextlib import contextmanager
from html import escape

COS30 = math.cos(math.radians(30))

# Brand palette (docs/assets/BRIEF.md) and roles.
NAVY = "#0b1f3a"
DEEP_NAVY = "#071426"
SKY = "#7dd3fc"
SEA = "#38bdf8"
OCEAN = "#0284c7"
ABYSS = "#075985"
SAND = "#fde68a"
FOAM = "#e0f2fe"
SLATE = "#64748b"
VIOLET = "#c4b5fd"
CUBE = (SKY, OCEAN, ABYSS)  # an image: the logo's cube
GHOST = ("#335a7a", "#1f4566", "#183a58")
KEEPER = (SAND, "#d9b44a", "#b8952f")  # tidekeeper itself
MACHINE = ("#94a3b8", "#64748b", "#475569")  # servers, API endpoints
POD = ("#64748b", "#475569", "#334155")  # workloads
PLATFORM = ("#1e3a5f", "#16304f", "#112742")  # registries, clusters
CLOUD = (VIOLET, "#8b7fd6", "#6d63b8")  # an identity provider
ARTIFACT = ("#e2e8f0", "#cbd5e1", "#94a3b8")  # a referrer: signature, SBOM (thin sheets)

SANS = "Inter, 'Segoe UI', Helvetica, Arial, sans-serif"
MONO = "'JetBrains Mono', ui-monospace, Menlo, Consolas, monospace"

# Timeline, in seconds.
INTRO, PER_STEP, OUTRO, FADE = 1.0, 2.6, 3.4, 0.45


def clamp(v, lo=0.0, hi=1.0):
    return max(lo, min(hi, v))


def ease(p):
    return p * p * (3 - 2 * p)


class Scene:
    def __init__(self, width, height, origin, unit):
        self.width, self.height = width, height
        self.ox, self.oy = origin
        self.unit = unit
        self.items = []  # (depth, order, item): item is str or fn(t) -> str
        self.overlay = []  # world-tied flat elements (labels, arrows)
        self.page = []  # page elements (title, panel, quote)
        self.defs = []
        self.bounds = [math.inf, math.inf, -math.inf, -math.inf]
        self.cur = 0  # step of the elements being added
        self.nsteps = 0

    # -- time -------------------------------------------------------------
    @contextmanager
    def step(self, k):
        prev, self.cur = self.cur, k
        try:
            yield
        finally:
            self.cur = prev

    def duration(self):
        return INTRO + max(self.nsteps, 1) * PER_STEP + OUTRO

    def progress(self, t, step, delay=0.0):
        """0..1: how far the appearance of a step's element has gone at t."""
        if step <= 0 or t is None:
            return 1.0
        return ease(clamp((t - (INTRO + (step - 1) * PER_STEP) - delay) / FADE))

    def appear(self, svg, step=None, rise=10, delay=0.0):
        """Wrap static markup so it fades in (and rises) with its step."""
        k = self.cur if step is None else step
        if k <= 0:
            return svg

        def fn(t):
            p = self.progress(t, k, delay)
            if p <= 0:
                return ""
            if p >= 1:
                return svg
            return f'<g opacity="{p:.3f}" transform="translate(0 {rise * (1 - p):.1f})">{svg}</g>'

        return fn

    # -- projection -------------------------------------------------------
    def p(self, x, y, z=0.0):
        u = self.unit
        sx, sy = self.ox + (x - y) * COS30 * u, self.oy + (x + y) * 0.5 * u - z * u
        b = self.bounds
        b[0], b[1], b[2], b[3] = min(b[0], sx), min(b[1], sy), max(b[2], sx), max(b[3], sy)
        return sx, sy

    def _pts(self, pts):
        return " ".join(f"{a:.1f},{b:.1f}" for a, b in (self.p(*q) for q in pts))

    def add(self, depth, item):
        self.items.append((depth, len(self.items), self.appear(item) if isinstance(item, str) else item))

    def over(self, item):
        self.overlay.append(self.appear(item) if isinstance(item, str) else item)

    # -- primitives -------------------------------------------------------
    def poly(self, pts, fill, depth, opacity=1.0):
        op = f' opacity="{opacity}"' if opacity < 1 else ""
        self.add(depth, f'<polygon points="{self._pts(pts)}" fill="{fill}"{op}/>')

    def box_svg(self, x, y, z, w, d, h, colors):
        top, left, right = colors
        x2, y2, z2 = x + w, y + d, z + h
        faces = [
            ([(x, y2, z), (x2, y2, z), (x2, y2, z2), (x, y2, z2)], left),
            ([(x2, y, z), (x2, y2, z), (x2, y2, z2), (x2, y, z2)], right),
            ([(x, y, z2), (x2, y, z2), (x2, y2, z2), (x, y2, z2)], top),
        ]
        return "".join(f'<polygon points="{self._pts(f)}" fill="{c}"/>' for f, c in faces)

    def box(self, x, y, z, w, d, h, colors=CUBE, depth=None):
        dep = depth if depth is not None else x + w / 2 + y + d / 2 + z / 4
        self.add(dep, f"<g>{self.box_svg(x, y, z, w, d, h, colors)}</g>")

    def line(self, a, b, color, width, depth, dash=None, opacity=1.0):
        (x1, y1), (x2, y2) = self.p(*a), self.p(*b)
        da = f' stroke-dasharray="{dash}"' if dash else ""
        op = f' opacity="{opacity}"' if opacity < 1 else ""
        self.add(depth, f'<path d="M{x1:.1f},{y1:.1f} L{x2:.1f},{y2:.1f}" fill="none" stroke="{color}" stroke-width="{width}" stroke-linecap="round"{da}{op}/>')

    def raw(self, depth, svg):
        self.add(depth, svg)

    # -- flat text ----------------------------------------------------------
    def text_svg(self, xy, s, size=16, color=FOAM, weight=400, anchor="start", font=SANS, italic=False):
        st = ' font-style="italic"' if italic else ""
        return (f'<text x="{xy[0]:.1f}" y="{xy[1]:.1f}" font-family="{font}" font-size="{size}" '
                f'font-weight="{weight}" fill="{color}" text-anchor="{anchor}"{st}>{escape(s)}</text>')

    def text(self, xy, s, *a, **k):
        self.over(self.text_svg(xy, s, *a, **k))

    # -- output -----------------------------------------------------------
    def svg(self, title, desc, t=None):
        """The scene at time t (None: the final, static state)."""
        def render(items):
            return "".join(i if isinstance(i, str) else i(t) for i in items)

        body = render(i for _, _, i in sorted(self.items, key=lambda e: (e[0], e[1])))
        return (
            f'<svg xmlns="http://www.w3.org/2000/svg" width="{self.width}" height="{self.height}" '
            f'viewBox="0 0 {self.width} {self.height}" role="img" aria-labelledby="t d">'
            f'<title id="t">{escape(title)}</title><desc id="d">{escape(desc)}</desc>'
            f"<defs>{''.join(self.defs)}</defs>"
            f'<rect width="{self.width}" height="{self.height}" rx="28" fill="url(#bg)"/>'
            f"{body}{render(self.overlay)}{render(self.page)}</svg>\n"
        )


def background(scene):
    scene.defs.append(
        f'<linearGradient id="bg" x1="0" y1="0" x2="0" y2="1">'
        f'<stop offset="0" stop-color="{NAVY}"/><stop offset="1" stop-color="{DEEP_NAVY}"/></linearGradient>'
    )


# -- diagram vocabulary ---------------------------------------------------

def slab(scene, x, y, w, d, label=None, z=0.0, h=0.35, colors=PLATFORM, depth=None, sub=None):
    """A platform. Its name sits under its front corner, flat and small."""
    scene.box(x, y, z - h, w, d, h, colors, depth=depth if depth is not None else -60 + (x + y) / 100)
    if label:
        lx, ly = scene.p(x + w, y + d, z - h)
        scene.text((lx, ly + 26), label.upper(), 14, SLATE, 700, "middle", MONO)
        if sub:
            scene.text((lx, ly + 45), sub, 13, SLATE, 400, "middle", MONO)


def _ghost_svg(scene, x, y, z, size, height=None):
    x2, y2, z2 = x + size, y + size, z + (size if height is None else height)
    outline = [(x, y, z2), (x2, y, z2), (x2, y, z), (x2, y2, z), (x, y2, z), (x, y2, z2)]
    inner = [((x2, y2, z2), (x, y2, z2)), ((x2, y2, z2), (x2, y, z2)), ((x2, y2, z2), (x2, y2, z))]
    g = f'<polygon points="{scene._pts(outline)}" fill="{GHOST[1]}" fill-opacity="0.25" stroke="#4b7298" stroke-width="2" stroke-dasharray="7 6"/>'
    for a, b in inner:
        (x1_, y1_), (x2_, y2_) = scene.p(*a), scene.p(*b)
        g += f'<line x1="{x1_:.1f}" y1="{y1_:.1f}" x2="{x2_:.1f}" y2="{y2_:.1f}" stroke="#4b7298" stroke-width="2" stroke-dasharray="7 6"/>'
    return g


def ghost(scene, x, y, z, size, depth=None):
    """An image the tide takes: a dashed outline of a cube."""
    scene.add(depth if depth is not None else x + y + z / 4, f"<g>{_ghost_svg(scene, x, y, z, size)}</g>")


def washed(scene, x, y, z, size, colors=CUBE, depth=None, height=None):
    """A box that is there at first and, with the current step, sinks and
    becomes a ghost: what the tide takes. Flat boxes (an index) pass height."""
    k = scene.cur
    dep = depth if depth is not None else x + y + z / 4
    hh = size if height is None else height
    solid = scene.box_svg(x, y, z, size, size, hh, colors)
    hollow = _ghost_svg(scene, x, y, z, size, hh)
    sink = scene.unit * 0.5

    def fn(t):
        p = scene.progress(t, k) if k > 0 else 1.0
        if p <= 0:
            return f"<g>{solid}</g>"
        if p >= 1:
            return f"<g>{hollow}</g>"
        return (f'<g opacity="{1 - p:.3f}" transform="translate(0 {sink * p:.1f})">{solid}</g>'
                f'<g opacity="{p:.3f}">{hollow}</g>')

    scene.add(dep, fn)


def _bezier_len(x1, y1, cx, cy, x2, y2):
    pts = [((1 - u) ** 2 * x1 + 2 * (1 - u) * u * cx + u * u * x2, (1 - u) ** 2 * y1 + 2 * (1 - u) * u * cy + u * u * y2)
           for u in (i / 24 for i in range(25))]
    return sum(math.hypot(b[0] - a[0], b[1] - a[1]) for a, b in zip(pts, pts[1:]))


def arrow(scene, a, b, color=SKY, width=3, dash=None, label=None, bend=0, label_at=0.5):
    """A flat arrow between two world points; with a step it draws itself."""
    mid = f"arrow{color.strip('#')}"
    if not any(mid in d for d in scene.defs):
        scene.defs.append(
            f'<marker id="{mid}" viewBox="0 0 10 10" refX="8" refY="5" markerWidth="7" markerHeight="7" orient="auto-start-reverse">'
            f'<path d="M0,0 L10,5 L0,10 Z" fill="{color}"/></marker>'
        )
    (x1, y1), (x2, y2) = scene.p(*a), scene.p(*b)
    mx, my = (x1 + x2) / 2, (y1 + y2) / 2
    nx, ny = -(y2 - y1), x2 - x1
    ln = math.hypot(nx, ny) or 1
    cx, cy = mx + nx / ln * bend, my + ny / ln * bend
    length = _bezier_len(x1, y1, cx, cy, x2, y2)
    d = f"M{x1:.1f},{y1:.1f} Q{cx:.1f},{cy:.1f} {x2:.1f},{y2:.1f}"
    k = scene.cur
    base = f'fill="none" stroke="{color}" stroke-width="{width}" stroke-linecap="round"'

    def path(t):
        p = scene.progress(t, k) if k > 0 else 1.0
        if p <= 0:
            return ""
        if dash:
            mk = f' marker-end="url(#{mid})"' if p > 0.95 else ""
            return f'<path d="{d}" {base} stroke-dasharray="{dash}" opacity="{p:.3f}"{mk}/>'
        if p >= 1:
            return f'<path d="{d}" {base} marker-end="url(#{mid})"/>'
        return f'<path d="{d}" {base} stroke-dasharray="{length:.1f} {length:.1f}" stroke-dashoffset="{length * (1 - p):.1f}"/>'

    scene.overlay.append(path)
    if label:
        u = label_at
        lx = (1 - u) ** 2 * x1 + 2 * (1 - u) * u * cx + u * u * x2
        ly = (1 - u) ** 2 * y1 + 2 * (1 - u) * u * cy + u * u * y2
        w = len(label) * 7.6 + 16
        pill = (f'<rect x="{lx - w / 2:.1f}" y="{ly - 13:.1f}" width="{w:.1f}" height="24" rx="12" fill="{DEEP_NAVY}" stroke="{color}" stroke-width="1.2"/>'
                + scene.text_svg((lx, ly + 4), label, 12.5, color, 600, "middle", MONO))
        scene.overlay.append(scene.appear(pill, delay=FADE * 0.7, rise=0))


def badge(scene, at, n, dx=0, dy=0):
    """A numbered sand badge; it pops in with its step (n by default)."""
    x, y = scene.p(*at)
    x, y = x + dx, y + dy
    k = scene.cur or n
    body = (f'<circle cx="{x:.1f}" cy="{y:.1f}" r="15" fill="{SAND}" stroke="{DEEP_NAVY}" stroke-width="3"/>'
            + scene.text_svg((x, y + 5.5), str(n), 15, DEEP_NAVY, 800, "middle", SANS))

    def fn(t):
        p = scene.progress(t, k)
        if p <= 0:
            return ""
        s = 1 + 0.35 * math.sin(math.pi * p) if p < 1 else 1
        return f'<g transform="translate({x:.1f} {y:.1f}) scale({s:.3f}) translate({-x:.1f} {-y:.1f})" opacity="{min(1, p * 2):.3f}">{body}</g>'

    scene.overlay.append(fn)


def label(scene, at, s, color=FOAM, size=13, dx=0, dy=0, anchor="middle", weight=600):
    x, y = scene.p(*at)
    scene.text((x + dx, y + dy), s, size, color, weight, anchor, MONO)


def fog(scene, at, rx, ry):
    """Unknown usage: drifting fog."""
    if not any('id="fog"' in d for d in scene.defs):
        scene.defs.append('<filter id="fog" x="-50%" y="-50%" width="200%" height="200%"><feGaussianBlur stdDeviation="14"/></filter>')
    x, y = scene.p(*at)
    puffs = [(0, 0, 1, 0.0), (-0.45, 0.1, 0.7, 1.3), (0.45, -0.05, 0.75, 2.1), (0.1, -0.35, 0.6, 3.4), (-0.2, 0.35, 0.6, 4.6)]
    k = scene.cur

    def fn(t):
        p = scene.progress(t, k) if k > 0 else 1.0
        if p <= 0:
            return ""
        tt = round(t * 3) / 3 if t is not None else 0.0  # 3 updates/s: lighter GIFs
        g = "".join(
            f'<ellipse cx="{x + px * rx + 14 * math.sin(tt * 0.8 + ph):.1f}" cy="{y + py * ry + 5 * math.cos(tt * 0.6 + ph):.1f}" '
            f'rx="{rx * kk:.1f}" ry="{ry * kk:.1f}" fill="#cbd5e1" opacity="0.42"/>'
            for px, py, kk, ph in puffs
        )
        return f'<g filter="url(#fog)" opacity="{p:.3f}">{g}</g>'

    scene.overlay.append(fn)


def pulse(scene, at, color=SAND, period=1.6):
    """A ring that pulses while its step is active and after (a heartbeat)."""
    x, y = scene.p(*at)
    k = scene.cur

    def fn(t):
        if t is None or scene.progress(t, k) <= 0:
            return ""
        ph = ((t - INTRO - (k - 1) * PER_STEP) % period) / period
        return f'<circle cx="{x:.1f}" cy="{y:.1f}" r="{14 + 40 * ph:.1f}" fill="none" stroke="{color}" stroke-width="3" opacity="{0.8 * (1 - ph):.3f}"/>'

    scene.overlay.append(fn)


def steps(scene, items, x=1080, y=176, width=480):
    """The numbered panel on the right: the active step is lit, later ones dim."""
    rows = [(title, textwrap.wrap(body, 50, break_long_words=False, break_on_hyphens=False)) for title, body in items]
    scene.nsteps = len(rows)
    height = sum(34 + 22 * len(b) + 14 for _, b in rows) + 20
    scene.page.append(f'<rect x="{x - 24}" y="{y - 30}" width="{width + 24}" height="{height}" rx="16" fill="{DEEP_NAVY}" opacity="0.72"/>')
    cy = y
    for i, (title, body) in enumerate(rows, 1):
        g = (f'<circle cx="{x + 4}" cy="{cy - 5}" r="13" fill="{SAND}"/>'
             + scene.text_svg((x + 4, cy), str(i), 14, DEEP_NAVY, 800, "middle")
             + scene.text_svg((x + 30, cy), title, 18, FOAM, 700)
             + "".join(scene.text_svg((x + 30, cy + 26 + j * 22), line, 15, "#bae6fd") for j, line in enumerate(body)))
        top, h = cy - 26, 34 + 22 * len(body)

        def fn(t, g=g, i=i, top=top, h=h):
            if t is None:
                return g
            now = (t - INTRO) / PER_STEP + 1  # the current step, fractional
            done = INTRO + scene.nsteps * PER_STEP
            if t >= done:
                return g
            lit = clamp((now - i + 0.15) / 0.3)  # this step has started
            dim = 0.32 + 0.68 * lit
            active = i <= now < i + 1
            hl = (f'<rect x="{x - 14}" y="{top:.1f}" width="{width + 4}" height="{h + 6}" rx="10" fill="{SAND}" opacity="0.07"/>'
                  f'<rect x="{x - 14}" y="{top:.1f}" width="4" height="{h + 6}" rx="2" fill="{SAND}"/>') if active else ""
            return f'{hl}<g opacity="{dim:.3f}">{g}</g>'

        scene.page.append(fn)
        cy += 34 + 22 * len(body) + 14
    return y - 30 + height


def header(scene, title, subtitle, quote):
    scene.page.append(scene.text_svg((64, 80), title, 36, FOAM, 700))
    scene.page.append(scene.text_svg((64, 116), subtitle, 18, SKY))
    full = "≈ " + quote

    def fn(t):
        if t is None:
            return scene.text_svg((64, scene.height - 40), full, 20, SAND, 500, font=MONO, italic=True)
        start = INTRO + scene.nsteps * PER_STEP + 0.2
        n = int(clamp((t - start) / 1.4) * len(full))
        return scene.text_svg((64, scene.height - 40), full[:n], 20, SAND, 500, font=MONO, italic=True) if n else ""

    scene.page.append(fn)


def at_time(step):
    """Seconds at which a (possibly fractional) step starts."""
    return INTRO + (step - 1) * PER_STEP


def _interp(keys, t, final):
    """Linear interpolation over (step, value) keyframes at time t."""
    if t is None:
        return final
    times = [at_time(k) for k, _ in keys]
    if t <= times[0]:
        return keys[0][1]
    for (t0, (_, v0)), (t1, (_, v1)) in zip(zip(times, keys), zip(times[1:], keys[1:])):
        if t <= t1:
            u = ease(clamp((t - t0) / max(t1 - t0, 1e-6)))
            if isinstance(v0, tuple):
                return tuple(a + (b - a) * u for a, b in zip(v0, v1))
            return v0 + (v1 - v0) * u
    return keys[-1][1]


def mover(scene, keys, size=0.8, colors=KEEPER, height=0.25, label_text=None, label_color=SAND, until=None):
    """A small box travelling through world points: [(step, (x, y, z)), ...].
    It appears at the first key and, with `until`, vanishes at that step
    (when a fixed element takes its place); in the static view it is shown at
    its last point unless it vanishes."""
    def fn(t):
        if t is None and until is not None:
            return ""
        x, y, z = _interp(keys, t, keys[-1][1])
        if t is not None and (t < at_time(keys[0][0]) - 0.01 or (until is not None and t >= at_time(until))):
            return ""
        body = scene.box_svg(x - size / 2, y - size / 2, z, size, size, height, colors)
        if label_text:
            lx, ly = scene.p(x - size / 2, y - size / 2, z + height)
            body += scene.text_svg((lx, ly - 10), label_text, 12, label_color, 700, "middle", MONO)
        return f"<g>{body}</g>"

    scene.overlay.append(fn)


def status(scene, at, seq, size=12, dx=0, dy=0):
    """A label whose text changes over time: seq = [(step, text, colour), ...]."""
    x, y = scene.p(*at)
    x, y = x + dx, y + dy

    def fn(t):
        cur = None
        for k, s, c in seq:
            if t is None or scene.progress(t, k) > 0:
                cur = (k, s, c)
        if cur is None:
            return ""
        p = scene.progress(t, cur[0]) if t is not None else 1
        return f'<g opacity="{max(p, 0.0):.3f}">{scene.text_svg((x, y), cur[1], size, cur[2], 700, "middle", MONO)}</g>'

    scene.overlay.append(fn)


def gauge(scene, xy, keys, limit, label_text, unit="%", width=260, maximum=100):
    """A flat bar whose value follows keyframes, with a limit mark."""
    x, y = xy

    def fn(t):
        v = _interp(keys, t, keys[-1][1])
        if t is not None and t < at_time(keys[0][0]):
            return ""
        over = v > limit
        fill = SLATE if over else SKY
        w = width * clamp(v / maximum)
        lx = x + width * clamp(limit / maximum)
        txt = f"{label_text} {v:.0f}{unit} / limit {limit:.0f}{unit}"
        return (f'<rect x="{x}" y="{y}" width="{width}" height="12" rx="6" fill="#16304f"/>'
                f'<rect x="{x}" y="{y}" width="{w:.1f}" height="12" rx="6" fill="{fill}"/>'
                f'<line x1="{lx:.1f}" y1="{y - 6}" x2="{lx:.1f}" y2="{y + 18}" stroke="{SAND}" stroke-width="3"/>'
                + scene.text_svg((x, y - 12), txt, 13, SAND if over else FOAM, 700, "start", MONO))

    scene.overlay.append(fn)
