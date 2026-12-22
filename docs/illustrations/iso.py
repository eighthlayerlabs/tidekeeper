"""A tiny isometric SVG engine for tidekeeper's illustrations (stdlib only).

World coordinates: x runs to the lower right, y to the lower left, z up.
Shapes are painted far to near (by depth), so later code needs no z-buffer.
Colours come from docs/assets/BRIEF.md.
"""

import math
from html import escape

COS30 = math.cos(math.radians(30))

# Brand palette (docs/assets/BRIEF.md) plus derived shades.
NAVY = "#0b1f3a"
DEEP_NAVY = "#071426"
SKY = "#7dd3fc"
SEA = "#38bdf8"
OCEAN = "#0284c7"
ABYSS = "#075985"
SAND = "#fde68a"
FOAM = "#e0f2fe"
SLATE = "#64748b"
CUBE = (SKY, OCEAN, ABYSS)  # top, left, right faces: the logo's cube
GHOST = ("#335a7a", "#1f4566", "#183a58")  # a cube the tide takes
DOCK = ("#1e3a5f", "#16304f", "#112742")
WOOD = ("#8a6a3d", "#6b512e", "#5a4426")

SANS = "Inter, 'Segoe UI', Helvetica, Arial, sans-serif"
MONO = "'JetBrains Mono', ui-monospace, Menlo, Consolas, monospace"


class Scene:
    def __init__(self, width, height, origin, unit):
        self.width, self.height = width, height
        self.ox, self.oy = origin
        self.unit = unit
        self.items = []  # (depth, order, svg)
        self.overlay = []  # flat 2D elements tied to the world (labels, arrows)
        self.page = []  # page elements outside the fitted world (title, panel)
        self.defs = []
        self.bounds = [math.inf, math.inf, -math.inf, -math.inf]
        self.fit = None  # (x0, y0, x1, y1): fit the world into this page box

    # -- projection -------------------------------------------------------
    def p(self, x, y, z=0.0):
        u = self.unit
        sx, sy = self.ox + (x - y) * COS30 * u, self.oy + (x + y) * 0.5 * u - z * u
        b = self.bounds
        b[0], b[1], b[2], b[3] = min(b[0], sx), min(b[1], sy), max(b[2], sx), max(b[3], sy)
        return sx, sy

    def _pts(self, pts):
        return " ".join(f"{a:.1f},{b:.1f}" for a, b in (self.p(*q) for q in pts))

    def add(self, depth, svg):
        self.items.append((depth, len(self.items), svg))

    # -- primitives -------------------------------------------------------
    def poly(self, pts, fill, depth, opacity=1.0, stroke=None, extra=""):
        st = f' stroke="{stroke}" stroke-width="1"' if stroke else ""
        op = f' opacity="{opacity}"' if opacity < 1 else ""
        self.add(depth, f'<polygon points="{self._pts(pts)}" fill="{fill}"{st}{op}{extra}/>')

    def box(self, x, y, z, w, d, h, colors=CUBE, opacity=1.0, depth=None):
        top, left, right = colors
        dep = depth if depth is not None else x + w / 2 + y + d / 2 + z / 4
        x2, y2, z2 = x + w, y + d, z + h
        faces = [
            ([(x, y2, z), (x2, y2, z), (x2, y2, z2), (x, y2, z2)], left),
            ([(x2, y, z), (x2, y2, z), (x2, y2, z2), (x2, y, z2)], right),
            ([(x, y, z2), (x2, y, z2), (x2, y2, z2), (x, y2, z2)], top),
        ]
        g = "".join(f'<polygon points="{self._pts(f)}" fill="{c}"/>' for f, c in faces)
        op = f' opacity="{opacity}"' if opacity < 1 else ""
        self.add(dep, f"<g{op}>{g}</g>")

    def prism(self, cx, cy, z, r, h, sides, colors, depth=None, taper=1.0, cap=True):
        """A vertical prism (lighthouse tower), optionally tapered at the top."""
        dep = depth if depth is not None else cx + cy + z / 4
        ring = lambda rr, zz: [  # noqa: E731
            (cx + rr * math.cos(2 * math.pi * i / sides), cy + rr * math.sin(2 * math.pi * i / sides), zz)
            for i in range(sides)
        ]
        lo, hi = ring(r, z), ring(r * taper, z + h)
        parts = []
        for i in range(sides):
            j = (i + 1) % sides
            mid = (lo[i][0] + lo[j][0]) / 2 - cx, (lo[i][1] + lo[j][1]) / 2 - cy
            if mid[0] + mid[1] <= 0:  # faces away from the viewer
                continue
            shade = colors[1] if mid[1] > mid[0] else colors[2]
            parts.append(f'<polygon points="{self._pts([lo[i], lo[j], hi[j], hi[i]])}" fill="{shade}"/>')
        if cap:
            parts.append(f'<polygon points="{self._pts(hi)}" fill="{colors[0]}"/>')
        self.add(dep, "<g>" + "".join(parts) + "</g>")

    def line(self, a, b, color, width, depth, dash=None, opacity=1.0, curve=0.0):
        (x1, y1), (x2, y2) = self.p(*a), self.p(*b)
        da = f' stroke-dasharray="{dash}"' if dash else ""
        op = f' opacity="{opacity}"' if opacity < 1 else ""
        if curve:
            mx, my = (x1 + x2) / 2, (y1 + y2) / 2 + curve
            d = f"M{x1:.1f},{y1:.1f} Q{mx:.1f},{my:.1f} {x2:.1f},{y2:.1f}"
        else:
            d = f"M{x1:.1f},{y1:.1f} L{x2:.1f},{y2:.1f}"
        self.add(depth, f'<path d="{d}" fill="none" stroke="{color}" stroke-width="{width}" stroke-linecap="round"{da}{op}/>')

    def waves(self, x0, x1, y, z, color, depth, amp=0.12, step=0.8, width=2, opacity=0.7):
        d, x = [], x0
        sx, sy = self.p(x, y, z)
        d.append(f"M{sx:.1f},{sy:.1f}")
        up = True
        while x < x1:
            nx = min(x + step, x1)
            cx_, cy_ = self.p((x + nx) / 2, y, z + (amp if up else -amp))
            ex, ey = self.p(nx, y, z)
            d.append(f"Q{cx_:.1f},{cy_:.1f} {ex:.1f},{ey:.1f}")
            x, up = nx, not up
        self.add(depth, f'<path d="{" ".join(d)}" fill="none" stroke="{color}" stroke-width="{width}" opacity="{opacity}" stroke-linecap="round"/>')

    def raw(self, depth, svg):
        self.add(depth, svg)

    # -- flat overlay (always readable, never isometric) -------------------
    def text(self, xy, s, size=16, color=FOAM, weight=400, anchor="start", font=SANS, italic=False, opacity=1.0):
        st = ' font-style="italic"' if italic else ""
        op = f' opacity="{opacity}"' if opacity < 1 else ""
        self.overlay.append(
            f'<text x="{xy[0]:.1f}" y="{xy[1]:.1f}" font-family="{font}" font-size="{size}" '
            f'font-weight="{weight}" fill="{color}" text-anchor="{anchor}"{st}{op}>{escape(s)}</text>'
        )

    def tag(self, at, label, sub=None, color=FOAM, border=SKY, dy=-14):
        """A label pinned above a world point."""
        x, y = self.p(*at)
        w = max(len(label), len(sub or "")) * 8.4 + 20
        h = 24 if not sub else 42
        top = y + dy - h
        self.overlay.append(
            f'<line x1="{x:.1f}" y1="{y:.1f}" x2="{x:.1f}" y2="{top + h:.1f}" stroke="{border}" stroke-width="1.5" opacity="0.8"/>'
            f'<rect x="{x - w / 2:.1f}" y="{top:.1f}" width="{w:.1f}" height="{h}" rx="7" fill="{DEEP_NAVY}" stroke="{border}" stroke-width="1.5"/>'
        )
        self.text((x, top + 17), label, 14, color, 600, "middle", MONO)
        if sub:
            self.text((x, top + 34), sub, 12, SLATE, 400, "middle", MONO)

    def _transform(self):
        if not self.fit:
            return ""
        x0, y0, x1, y1 = self.fit
        bx0, by0, bx1, by1 = self.bounds
        m = 70  # room for labels around the projected geometry
        bx0, by0, bx1, by1 = bx0 - m, by0 - m, bx1 + m, by1 + m
        k = min((x1 - x0) / (bx1 - bx0), (y1 - y0) / (by1 - by0), 1.25)
        tx = x0 + ((x1 - x0) - (bx1 - bx0) * k) / 2 - bx0 * k
        ty = y0 + ((y1 - y0) - (by1 - by0) * k) / 2 - by0 * k
        return f' transform="translate({tx:.1f} {ty:.1f}) scale({k:.3f})"'

    def svg(self, title, desc):
        body = "".join(s for _, _, s in sorted(self.items))
        return (
            f'<svg xmlns="http://www.w3.org/2000/svg" width="{self.width}" height="{self.height}" '
            f'viewBox="0 0 {self.width} {self.height}" role="img" aria-labelledby="t d">'
            f"<title id=\"t\">{escape(title)}</title><desc id=\"d\">{escape(desc)}</desc>"
            f"<defs>{''.join(self.defs)}</defs>"
            f'<rect width="{self.width}" height="{self.height}" rx="28" fill="url(#bg)"/>'
            f"{body}{''.join(self.overlay)}{''.join(self.page)}</svg>\n"
        )


def background(scene):
    scene.defs.append(
        f'<linearGradient id="bg" x1="0" y1="0" x2="0" y2="1">'
        f'<stop offset="0" stop-color="{NAVY}"/><stop offset="1" stop-color="{DEEP_NAVY}"/></linearGradient>'
    )


def sea_slab(scene, x0, y0, x1, y1, top, bottom, depth):
    """A cut-away block of sea: translucent sides show what sank."""
    scene.defs.append(
        '<linearGradient id="seaside" x1="0" y1="0" x2="0" y2="1">'
        '<stop offset="0" stop-color="#0e4a7a" stop-opacity="0.92"/>'
        '<stop offset="1" stop-color="#062a4a" stop-opacity="0.97"/></linearGradient>'
    )
    scene.poly([(x0, y1, bottom), (x1, y1, bottom), (x1, y1, top), (x0, y1, top)], "url(#seaside)", depth, opacity=0.9)
    scene.poly([(x1, y0, bottom), (x1, y1, bottom), (x1, y1, top), (x1, y0, top)], "url(#seaside)", depth, opacity=0.8)
    # The water line on the cut faces.
    scene.line((x0, y1, top), (x1, y1, top), SKY, 2, depth + 0.01, opacity=0.8)
    scene.line((x1, y0, top), (x1, y1, top), SKY, 2, depth + 0.01, opacity=0.8)


def keeper(scene, x, y, z, depth):
    """The keeper: a small figure with a lantern."""
    scene.box(x - 0.16, y - 0.16, z, 0.32, 0.32, 0.65, ("#334155", "#1e293b", "#0f172a"), depth=depth)
    scene.box(x - 0.2, y - 0.2, z + 0.65, 0.4, 0.4, 0.6, (SAND, "#d9b44a", "#b8952f"), depth=depth + 0.01)
    hx, hy = scene.p(x, y, z + 1.5)
    scene.raw(depth + 0.02, f'<circle cx="{hx:.1f}" cy="{hy:.1f}" r="{scene.unit * 0.22:.1f}" fill="#f2c9a0"/>')
    cx_, cy_ = scene.p(x + 0.05, y + 0.05, z + 1.72)
    scene.raw(depth + 0.03, f'<path d="M{cx_ - 12:.1f},{cy_:.1f} L{cx_ + 12:.1f},{cy_:.1f} L{cx_:.1f},{cy_ - 13:.1f} Z" fill="{ABYSS}"/>')
    lx, ly = scene.p(x + 0.45, y + 0.12, z + 0.9)
    scene.raw(
        depth + 0.04,
        f'<circle cx="{lx:.1f}" cy="{ly:.1f}" r="{scene.unit * 0.3:.1f}" fill="{SAND}" opacity="0.25"/>'
        f'<rect x="{lx - 5:.1f}" y="{ly - 7:.1f}" width="10" height="13" rx="2" fill="{SAND}"/>',
    )


def lighthouse(scene, x, y, z, depth, beam_to=1):
    """A lighthouse: white tower, two blue bands, sand lantern room."""
    h, r, taper = 4.2, 1.0, 0.7
    scene.prism(x, y, z, r, h, 12, ("#cbd5e1", "#e2e8f0", "#94a3b8"), depth=depth, taper=taper)
    for k, zz in enumerate((1.1, 2.6)):
        r0 = r * (1 - (1 - taper) * zz / h)
        r1 = r * (1 - (1 - taper) * (zz + 0.5) / h)
        scene.prism(x, y, z + zz, r0 + 0.01, 0.5, 12, (OCEAN, OCEAN, ABYSS), depth=depth + 0.01 + k * 0.001, taper=r1 / r0, cap=False)
    scene.prism(x, y, z + h, 0.55, 0.7, 8, (SAND, SAND, "#d9b44a"), depth=depth + 0.02)
    scene.prism(x, y, z + h + 0.7, 0.75, 0.2, 8, (NAVY, "#1e293b", "#0f172a"), depth=depth + 0.03, taper=0.15)
    bx, by = scene.p(x, y, z + h + 0.35)
    scene.defs.append(
        f'<linearGradient id="beam" x1="{0 if beam_to > 0 else 1}" y1="0" x2="{1 if beam_to > 0 else 0}" y2="0">'
        f'<stop offset="0" stop-color="{SAND}" stop-opacity="0.5"/><stop offset="1" stop-color="{SAND}" stop-opacity="0"/></linearGradient>'
    )
    L = 420 * beam_to
    scene.raw(depth + 0.025, f'<path d="M{bx:.1f},{by - 6:.1f} L{bx + L:.1f},{by - 70:.1f} L{bx + L:.1f},{by + 40:.1f} L{bx:.1f},{by + 6:.1f} Z" fill="url(#beam)"/>')


def bollard(scene, x, y, z, depth):
    scene.prism(x, y, z, 0.22, 0.45, 10, ("#475569", "#334155", "#1e293b"), depth=depth)
    scene.prism(x, y, z + 0.45, 0.3, 0.1, 10, ("#64748b", "#475569", "#334155"), depth=depth + 0.001)


def ship(scene, x, y, name, depth):
    """A small boat at sea level (z = -0.8), bow towards the dock."""
    z = -0.8
    scene.box(x, y, z - 0.1, 2.6, 1.1, 0.55, ("#e2e8f0", "#cbd5e1", "#94a3b8"), depth=depth)
    scene.box(x + 0.9, y + 0.25, z + 0.45, 1.0, 0.6, 0.55, (FOAM, "#bae6fd", "#7dd3fc"), depth=depth + 0.01)
    scene.line((x + 1.4, y + 0.55, z + 1.0), (x + 1.4, y + 0.55, z + 2.6), "#94a3b8", 3, depth + 0.02)
    fx, fy = scene.p(x + 1.4, y + 0.55, z + 2.6)
    scene.raw(depth + 0.03, f'<path d="M{fx:.1f},{fy:.1f} l26,6 l-26,8 Z" fill="{SAND}"/>')
    scene.waves(x - 0.6, x + 3.2, y + 1.3, z, FOAM, depth + 0.04, amp=0.1, step=0.55, opacity=0.6)
    return name


# -- sober diagram vocabulary ---------------------------------------------

KEEPER = (SAND, "#d9b44a", "#b8952f")  # tidekeeper itself
MACHINE = ("#94a3b8", "#64748b", "#475569")  # servers, API endpoints
POD = ("#64748b", "#475569", "#334155")  # workloads
PLATFORM = ("#1e3a5f", "#16304f", "#112742")  # registries, clusters
CLOUD = ("#c4b5fd", "#8b7fd6", "#6d63b8")  # an identity provider


def slab(scene, x, y, w, d, label=None, z=0.0, h=0.35, colors=PLATFORM, depth=None, sub=None):
    """A platform. Its label sits at the front corner, flat and small."""
    scene.box(x, y, z - h, w, d, h, colors, depth=depth if depth is not None else -60 + (x + y) / 100)
    if label:
        lx, ly = scene.p(x + w, y + d, z - h)
        scene.text((lx, ly + 26), label.upper(), 14, SLATE, 700, "middle", MONO)
        if sub:
            scene.text((lx, ly + 45), sub, 13, SLATE, 400, "middle", MONO)


def ghost(scene, x, y, z, size, depth=None):
    """An image the tide takes: a dashed outline of a cube."""
    dep = depth if depth is not None else x + y + z / 4
    x2, y2, z2 = x + size, y + size, z + size
    outline = [(x, y, z2), (x2, y, z2), (x2, y, z), (x2, y2, z), (x, y2, z), (x, y2, z2)]
    inner = [((x2, y2, z2), (x, y2, z2)), ((x2, y2, z2), (x2, y, z2)), ((x2, y2, z2), (x2, y2, z))]
    g = f'<polygon points="{scene._pts(outline)}" fill="{GHOST[1]}" fill-opacity="0.25" stroke="#4b7298" stroke-width="2" stroke-dasharray="7 6"/>'
    for a, b in inner:
        (x1_, y1_), (x2_, y2_) = scene.p(*a), scene.p(*b)
        g += f'<line x1="{x1_:.1f}" y1="{y1_:.1f}" x2="{x2_:.1f}" y2="{y2_:.1f}" stroke="#4b7298" stroke-width="2" stroke-dasharray="7 6"/>'
    scene.add(dep, f"<g>{g}</g>")


def arrow(scene, a, b, color=SKY, width=3, dash=None, label=None, bend=0, label_at=0.5, depth=500):
    """A flat arrow between two world points, drawn above the scene."""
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
    da = f' stroke-dasharray="{dash}"' if dash else ""
    scene.overlay.append(
        f'<path d="M{x1:.1f},{y1:.1f} Q{cx:.1f},{cy:.1f} {x2:.1f},{y2:.1f}" fill="none" stroke="{color}" '
        f'stroke-width="{width}" stroke-linecap="round"{da} marker-end="url(#{mid})"/>'
    )
    if label:
        t = label_at
        lx = (1 - t) ** 2 * x1 + 2 * (1 - t) * t * cx + t * t * x2
        ly = (1 - t) ** 2 * y1 + 2 * (1 - t) * t * cy + t * t * y2
        w = len(label) * 7.6 + 16
        scene.overlay.append(f'<rect x="{lx - w / 2:.1f}" y="{ly - 13:.1f}" width="{w:.1f}" height="24" rx="12" fill="{DEEP_NAVY}" stroke="{color}" stroke-width="1.2"/>')
        scene.text((lx, ly + 4), label, 12.5, color, 600, "middle", MONO)


def badge(scene, at, n, dx=0, dy=0):
    x, y = scene.p(*at)
    x, y = x + dx, y + dy
    scene.overlay.append(f'<circle cx="{x:.1f}" cy="{y:.1f}" r="15" fill="{SAND}" stroke="{DEEP_NAVY}" stroke-width="3"/>')
    scene.text((x, y + 5.5), str(n), 15, DEEP_NAVY, 800, "middle", SANS)


def label(scene, at, s, color=FOAM, size=13, dx=0, dy=0, anchor="middle", weight=600):
    x, y = scene.p(*at)
    scene.text((x + dx, y + dy), s, size, color, weight, anchor, MONO)


def fog(scene, at, rx, ry):
    if not any('id="fog"' in d for d in scene.defs):
        scene.defs.append('<filter id="fog" x="-50%" y="-50%" width="200%" height="200%"><feGaussianBlur stdDeviation="14"/></filter>')
    x, y = scene.p(*at)
    puffs = [(0, 0, 1), (-0.45, 0.1, 0.7), (0.45, -0.05, 0.75), (0.1, -0.35, 0.6), (-0.2, 0.35, 0.6)]
    g = "".join(
        f'<ellipse cx="{x + px * rx:.1f}" cy="{y + py * ry:.1f}" rx="{rx * k:.1f}" ry="{ry * k:.1f}" fill="#cbd5e1" opacity="0.42"/>'
        for px, py, k in puffs
    )
    scene.overlay.append(f'<g filter="url(#fog)">{g}</g>')


def steps(scene, items, x=1080, y=176, width=480):
    """The numbered explanation panel on the right."""
    import textwrap

    rows = []
    for title, body in items:
        rows.append((title, textwrap.wrap(body, 50, break_long_words=False, break_on_hyphens=False)))
    height = sum(34 + 22 * len(b) + 14 for _, b in rows) + 20
    out = scene.overlay
    scene.overlay = scene.page
    scene.overlay.append(f'<rect x="{x - 24}" y="{y - 30}" width="{width + 24}" height="{height}" rx="16" fill="{DEEP_NAVY}" opacity="0.72"/>')
    cy = y
    for i, (title, body) in enumerate(rows, 1):
        scene.overlay.append(f'<circle cx="{x + 4}" cy="{cy - 5}" r="13" fill="{SAND}"/>')
        scene.text((x + 4, cy), str(i), 14, DEEP_NAVY, 800, "middle")
        scene.text((x + 30, cy), title, 18, FOAM, 700)
        for j, line in enumerate(body):
            scene.text((x + 30, cy + 26 + j * 22), line, 15, "#bae6fd")
        cy += 34 + 22 * len(body) + 14
    scene.overlay = out
    return y - 30 + height


def header(scene, title, subtitle, quote):
    out = scene.overlay
    scene.overlay = scene.page
    scene.text((64, 80), title, 36, FOAM, 700)
    scene.text((64, 116), subtitle, 18, SKY)
    scene.text((64, scene.height - 40), "≈ " + quote, 20, SAND, 500, font=MONO, italic=True)
    scene.overlay = out
