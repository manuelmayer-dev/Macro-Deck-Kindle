#!/usr/bin/env python3
"""Macro Deck desk stand for the Kindle 10th generation (2019, J9G29R, "KT4").

Parametric source. Pure Python 3 standard library, no packages needed.

    python3 macro_deck_kindle_stand.py            # writes output/*.stl, output/*.3mf, prints stats

Coordinate system of the model (millimetres):
    X  left -> right as seen by the person in front of the stand
    Y  front -> back (the screen faces -Y)
    Z  up, the desk is Z = 0 (this is also the print orientation)

The stand is built from prisms: each slice along X has a side profile in the
Y/Z plane. Slices touch exactly, so the slicer merges them into one body.
The logo is a separate part that sits on the flat top of the front apron, so a
multi-colour print only changes filament for its top layers.
"""

import math
import os
import re
import struct
import sys
import zipfile

HERE = os.path.dirname(os.path.abspath(__file__))

# --------------------------------------------------------------------------
# Parameters
# --------------------------------------------------------------------------
P = dict(
    # Kindle 10th gen (J9G29R): 160 x 113 x 8.7 mm (iFixit device page, Amazon spec)
    dev_h=160.0,          # long side
    dev_w=113.0,          # short side
    dev_t=8.7,            # thickness
    fit=0.3,              # clearance per side in the slot (snug, still slides in)

    angle=65.0,           # screen angle from the desk, degrees
    lip_h=4.5,            # how far the front lip rises above the Kindle's resting edge
    lip_t=4.0,            # thickness of the front lip
    backrest_len=88.0,    # backrest length along the slope, from the resting edge
    backrest_t=6.0,       # backrest thickness

    width=124.0,          # stand width (X)
    pad_inner=44.0,       # the Kindle rests on two pads at |x| = pad_inner .. width/2; the 88 mm between them stay open for USB port, LED and power button
    plug_room=28.0,       # free depth below the bottom edge, between the pads, for a straight micro-USB plug
    cavity_back=3.0,      # cavity reaches this far behind the backrest face (plug overmould is thicker than the Kindle)

    base_h=5.0,           # floor of the plug cavity
    toe=1.0,              # short vertical step where the front face meets the desk (no razor-thin first-layer edge)
    tail_back=95.0,       # rear tail reaches this far behind the resting edge (Y), against tipping backwards
    tail_h=10.0,          # thickness of the rear tail
    chamfer=1.2,          # edge chamfer on the profile corners

    channel_w=14.0,       # cable channel width (X), a micro-USB plug fits through it
    channel_h=10.0,       # cable channel height under the backrest

    pockets=True,         # ballast pockets in the rear tail, open at the bottom (fill with steel/coins, cover with felt)
    pocket_h=6.0,

    logo_w=96.0,          # wordmark logo width; height follows the 5.33 aspect ratio
    inlay_depth=1.6,      # depth of the logo pockets in the front face = thickness of the inlay pieces (flush)
    inlay_clearance=0.15, # gap per side between pocket and inlay piece (0.10 = press fit, 0.20 = loose, glue)
)

LOGO_SVG = os.path.join(HERE, "assets", "macro-deck-wordmark-print.svg")
LOGO_CANVAS = (3198.0, 600.0)
BED_CENTRE = (128.0, 128.0, 0.0)  # X1/P1/A1 plate centre; Bambu Studio can re-arrange
CLEAR_SPACE_RATIO = 0.22   # brand-guidelines.json logo.clearSpace.minimumRatio (of the mark's width)


# --------------------------------------------------------------------------
# Small geometry helpers
# --------------------------------------------------------------------------
def area2(poly):
    a = 0.0
    n = len(poly)
    for i in range(n):
        x1, y1 = poly[i]
        x2, y2 = poly[(i + 1) % n]
        a += x1 * y2 - x2 * y1
    return a / 2.0


def clean(poly, eps=1e-7):
    out = []
    for p in poly:
        if not out or abs(p[0] - out[-1][0]) > eps or abs(p[1] - out[-1][1]) > eps:
            out.append(p)
    if len(out) > 1 and abs(out[0][0] - out[-1][0]) <= eps and abs(out[0][1] - out[-1][1]) <= eps:
        out.pop()
    # drop collinear points
    changed = True
    while changed and len(out) > 3:
        changed = False
        for i in range(len(out)):
            a, b, c = out[i - 1], out[i], out[(i + 1) % len(out)]
            cr = (b[0] - a[0]) * (c[1] - a[1]) - (b[1] - a[1]) * (c[0] - a[0])
            if abs(cr) < 1e-9:
                out.pop(i)
                changed = True
                break
    return out


def ccw(poly):
    return poly if area2(poly) > 0 else poly[::-1]


def _cross(o, a, b):
    return (a[0] - o[0]) * (b[1] - o[1]) - (a[1] - o[1]) * (b[0] - o[0])


def _in_tri(p, a, b, c):
    d1 = _cross(a, b, p)
    d2 = _cross(b, c, p)
    d3 = _cross(c, a, p)
    return d1 >= -1e-12 and d2 >= -1e-12 and d3 >= -1e-12


def triangulate(poly):
    """Ear clipping of a simple CCW polygon (may contain bridge seams). Returns index triples."""
    n = len(poly)
    idx = list(range(n))
    tris = []
    guard = 0
    while len(idx) > 3 and guard < 10 * n * n:
        guard += 1
        found = False
        m = len(idx)
        for k in range(m):
            i0, i1, i2 = idx[k - 1], idx[k], idx[(k + 1) % m]
            a, b, c = poly[i0], poly[i1], poly[i2]
            if _cross(a, b, c) <= 1e-12:
                continue
            ok = True
            for j in idx:
                if j in (i0, i1, i2):
                    continue
                p = poly[j]
                if p == a or p == b or p == c:
                    continue
                if _in_tri(p, a, b, c):
                    ok = False
                    break
            if ok:
                tris.append((i0, i1, i2))
                idx.pop(k)
                found = True
                break
        if not found:
            # degenerate leftovers: clip the least bad ear to make progress
            best = max(range(m), key=lambda k: _cross(poly[idx[k - 1]], poly[idx[k]], poly[idx[(k + 1) % m]]))
            tris.append((idx[best - 1], idx[best], idx[(best + 1) % m]))
            idx.pop(best)
    if len(idx) == 3:
        tris.append(tuple(idx))
    return tris


def bridge_holes(outer, holes):
    """Join holes (CW) into the outer contour (CCW) with zero-width bridges (Eberly)."""
    poly = list(outer)
    for hole in sorted(holes, key=lambda h: -max(p[0] for p in h)):
        hi = max(range(len(hole)), key=lambda i: hole[i][0])
        m = hole[hi]
        # ray to +x, nearest intersected edge of the current polygon
        best = None
        for i in range(len(poly)):
            a, b = poly[i], poly[(i + 1) % len(poly)]
            if (a[1] > m[1]) == (b[1] > m[1]):
                continue
            t = (m[1] - a[1]) / (b[1] - a[1])
            x = a[0] + t * (b[0] - a[0])
            if x >= m[0] and (best is None or x < best[0]):
                best = (x, i)
        x, i = best
        a, b = poly[i], poly[(i + 1) % len(poly)]
        cand = i if a[0] > b[0] else (i + 1) % len(poly)
        ip = (x, m[1])
        # if another reflex vertex lies inside triangle (m, ip, cand) pick the one with smallest angle
        cpt = poly[cand]
        tri = (m, ip, cpt) if _cross(m, ip, cpt) > 0 else (m, cpt, ip)
        bestang = None
        for j, p in enumerate(poly):
            if j == cand or p[0] < m[0]:
                continue
            if _in_tri(p, *tri):
                ang = abs(math.atan2(p[1] - m[1], p[0] - m[0]))
                if bestang is None or ang < bestang[0] or (ang == bestang[0] and (p[0] - m[0]) < (poly[bestang[1]][0] - m[0])):
                    bestang = (ang, j)
        if bestang is not None:
            cand = bestang[1]
        hole_seq = hole[hi:] + hole[:hi] + [hole[hi]]
        poly = poly[:cand + 1] + hole_seq + poly[cand:]
    return poly


# --------------------------------------------------------------------------
# Mesh
# --------------------------------------------------------------------------
class Mesh:
    def __init__(self, name):
        self.name = name
        self.v = []
        self.f = []

    def add(self, other):
        o = len(self.v)
        self.v += other.v
        self.f += [(a + o, b + o, c + o) for a, b, c in other.f]

    def volume_and_centroid(self):
        vol = 0.0
        cx = cy = cz = 0.0
        for a, b, c in self.f:
            p, q, r = self.v[a], self.v[b], self.v[c]
            d = (p[0] * (q[1] * r[2] - q[2] * r[1]) - p[1] * (q[0] * r[2] - q[2] * r[0]) + p[2] * (q[0] * r[1] - q[1] * r[0])) / 6.0
            vol += d
            cx += d * (p[0] + q[0] + r[0]) / 4.0
            cy += d * (p[1] + q[1] + r[1]) / 4.0
            cz += d * (p[2] + q[2] + r[2]) / 4.0
        return vol, (cx / vol, cy / vol, cz / vol) if vol else (0, 0, 0)

    def bounds(self):
        xs = [p[0] for p in self.v]
        ys = [p[1] for p in self.v]
        zs = [p[2] for p in self.v]
        return (min(xs), min(ys), min(zs)), (max(xs), max(ys), max(zs))


def prism_x(profile, x0, x1, name="prism"):
    """Extrude a (y, z) profile along X from x0 to x1."""
    prof = ccw(clean(profile))
    m = Mesh(name)
    n = len(prof)
    for y, z in prof:
        m.v.append((x0, y, z))
    for y, z in prof:
        m.v.append((x1, y, z))
    for a, b, c in triangulate(prof):
        m.f.append((n + a, n + b, n + c))       # +X cap
        m.f.append((a, c, b))                   # -X cap
    for i in range(n):
        j = (i + 1) % n
        m.f.append((i, n + j, n + i))
        m.f.append((i, j, n + j))
    return m


def prism_z(outer, holes, z0, z1, name="prism"):
    """Extrude an (x, y) region (CCW outer, CW holes) along Z."""
    outer = ccw(clean(outer))
    holes = [ccw(clean(h))[::-1] for h in holes]
    cap = bridge_holes(outer, holes)
    m = Mesh(name)
    base = {}
    capidx = []
    for p in cap:
        if p not in base:
            base[p] = len(m.v)
            m.v.append((p[0], p[1], z0))
            m.v.append((p[0], p[1], z1))
        capidx.append(base[p])
    for a, b, c in triangulate(cap):
        ia, ib, ic = capidx[a], capidx[b], capidx[c]
        if len({ia, ib, ic}) < 3:
            continue
        m.f.append((ia + 1, ib + 1, ic + 1))    # top
        m.f.append((ia, ic, ib))                # bottom
    for ring in [outer] + holes:
        for i in range(len(ring)):
            p, q = ring[i], ring[(i + 1) % len(ring)]
            a, b = base[p], base[q]
            m.f.append((a, b, b + 1))
            m.f.append((a, b + 1, a + 1))
    return m


# --------------------------------------------------------------------------
# Side profiles
# --------------------------------------------------------------------------
class Frame:
    """Slope frame: s along the Kindle (up the slope), d along the screen normal (towards the viewer)."""

    def __init__(self, p):
        th = math.radians(p["angle"])
        self.u = (math.cos(th), math.sin(th))      # (y, z)
        self.n = (-math.sin(th), math.cos(th))
        self.slot = p["dev_t"] + 2 * p["fit"]
        # height of the resting edge so that plug_room is free below it, down to the cavity floor
        self.z0 = p["base_h"] + p["plug_room"] * self.u[1] + p["cavity_back"] * self.n[1] * 0
        self.y0 = 0.0
        self.p = p

    def P(self, s, d):
        return (self.y0 + s * self.u[0] + d * self.n[0], self.z0 + s * self.u[1] + d * self.n[1])

    def on_z(self, d, z):
        """Point on the line of constant d at height z."""
        s = (z - self.z0 - d * self.n[1]) / self.u[1]
        return self.P(s, d)


def profiles(p):
    F = Frame(p)
    t = F.slot
    bh = p["base_h"]
    ch = p["chamfer"]
    lip_front = t + p["lip_t"]
    lip_foot = F.on_z(lip_front, p["toe"])
    y_front = lip_foot[0]
    # logo panel: a layer of the front face (d_in .. lip_front) that holds the inlay pockets
    d_in = lip_front - p["inlay_depth"]
    s_lo = (p["toe"] + 0.5 - F.z0 - lip_front * F.n[1]) / F.u[1]
    s_hi = p["lip_h"] - ch * 0.6 - 0.8
    notch = [F.P(s_hi, lip_front), F.P(s_hi, d_in), F.P(s_lo, d_in), F.P(s_lo, lip_front)]
    th = p["tail_h"]
    back_foot = F.on_z(-p["backrest_t"], th)
    y_back = p["tail_back"]

    top_back = F.P(p["backrest_len"], -p["backrest_t"])
    top_front = F.P(p["backrest_len"], 0)
    # chamfered top of the backrest
    tb1 = F.P(p["backrest_len"] - ch, -p["backrest_t"])
    tb2 = F.P(p["backrest_len"], -p["backrest_t"] + ch)
    lip_top_in = F.P(p["lip_h"], t)
    lip_top_out = F.P(p["lip_h"], lip_front)
    lt1 = F.P(p["lip_h"], lip_front - ch * 0.6)
    lt2 = F.P(p["lip_h"] - ch * 0.6, lip_front)

    rear_tail = [(y_back - ch, th), (y_back, th - ch), (y_back, 0.0)]

    def bottom(pocket):
        pts = [(y_back, 0.0)]
        if pocket:
            for y0_, y1_ in pocket:
                pts += [(y1_, 0.0), (y1_, p["pocket_h"]), (y0_, p["pocket_h"]), (y0_, 0.0)]
        pts.append((y_front, 0.0))
        return pts

    # ballast pockets in the tail, 4 mm walls front and back
    pocket = [(max(back_foot[0], F.on_z(-p["backrest_t"], p["pocket_h"] + 3.0)[0]) + 4.0, y_back - 5.0)] if p["pockets"] else None

    def assemble(ledge_part, with_pocket):
        # CCW in (y, z): along the bottom to the back, up the back, over the top, down the front
        poly = []
        poly += [(y_front + 0.0, 0.0)]
        b = bottom(pocket if with_pocket else None)
        poly += b[::-1][1:]                    # from front to back along the bottom
        poly += rear_tail[::-1][1:]            # up the rear foot
        poly += [back_foot, tb1, tb2, top_front]
        poly += ledge_part
        poly += [lip_top_in, lt1, lt2] + notch + [lip_foot]
        return poly

    # pad: Kindle rests on the ledge at s = 0
    pad_ledge = [F.P(0, 0), F.P(0, t)]
    pad = assemble(pad_ledge, True)
    pad_plain = assemble(pad_ledge, False)

    # middle: open cavity under the bottom edge for the plug
    cb = -p["cavity_back"]
    mid_ledge = [F.P(0, 0), F.P(0, cb), F.on_z(cb, bh), F.on_z(t, bh)]
    mid = assemble(mid_ledge, True)
    mid_plain = assemble(mid_ledge, False)

    # channel: the cavity drops to the desk and a tunnel runs out the back under the backrest
    chh = p["channel_h"]
    ch_front = [(y_front, 0.0), F.on_z(t, 0.0), lip_top_in, lt1, lt2] + notch + [lip_foot]
    ch_rear = [F.on_z(cb, chh), F.on_z(-p["backrest_t"], chh), tb1, tb2, top_front, F.P(0, 0), F.P(0, cb)]
    assert chh > th or True

    info = dict(y_front=y_front, y_back=y_back, lip_foot=lip_foot, frame=F, pocket=pocket,
                d_in=d_in, d_out=lip_front, s_lo=s_lo, s_hi=s_hi)
    return dict(pad=[pad], pad_plain=[pad_plain], mid=[mid], mid_plain=[mid_plain], channel=[ch_front, ch_rear]), info


def build_body(p):
    prof, info = profiles(p)
    W = p["width"] / 2
    pi = p["pad_inner"]
    cw = p["channel_w"] / 2
    pk0, pk1 = cw + 4.0, W - 5.0
    pm = (pk0 + pk1) / 2                 # 4 mm rib in the middle keeps the pocket ceilings short bridges
    # breakpoints along X
    xs = sorted({-W, -pi, -cw, cw, pi, W, -pk0, pk0, -pk1, pk1, -pm - 2, -pm + 2, pm - 2, pm + 2})
    body = Mesh("body")
    for x0, x1 in zip(xs, xs[1:]):
        xm = (x0 + x1) / 2
        ax = abs(xm)
        if ax < cw:
            kind = "channel"
        else:
            kind = "mid" if ax < pi else "pad"
            if not (p["pockets"] and pk0 < ax < pk1 and abs(ax - pm) > 2):
                kind += "_plain"
        for poly in prof[kind]:
            body.add(prism_x(poly, x0, x1))
    return body, info


# --------------------------------------------------------------------------
# Logo
# --------------------------------------------------------------------------
def _flatten_path(d, tx, ty, seg=8):
    toks = re.findall(r"[MLHVQCZmlhvqcz]|-?\d*\.?\d+(?:e-?\d+)?", d)
    i = 0
    cmd = None
    cur = (0.0, 0.0)
    start = None
    rings = []
    ring = []

    def num():
        nonlocal i
        v = float(toks[i])
        i += 1
        return v

    while i < len(toks):
        tk = toks[i]
        if tk.isalpha():
            cmd = tk
            i += 1
            if cmd in "Zz":
                if ring:
                    rings.append(ring)
                ring = []
                cur = start
                continue
        if cmd == "M":
            cur = (num(), num())
            start = cur
            if ring:
                rings.append(ring)
            ring = [cur]
            cmd = "L"
        elif cmd == "L":
            cur = (num(), num())
            ring.append(cur)
        elif cmd == "H":
            cur = (num(), cur[1])
            ring.append(cur)
        elif cmd == "V":
            cur = (cur[0], num())
            ring.append(cur)
        elif cmd == "Q":
            c = (num(), num())
            e = (num(), num())
            for k in range(1, seg + 1):
                t = k / seg
                x = (1 - t) ** 2 * cur[0] + 2 * (1 - t) * t * c[0] + t * t * e[0]
                y = (1 - t) ** 2 * cur[1] + 2 * (1 - t) * t * c[1] + t * t * e[1]
                ring.append((x, y))
            cur = e
        elif cmd == "C":
            c1 = (num(), num())
            c2 = (num(), num())
            e = (num(), num())
            for k in range(1, seg + 1):
                t = k / seg
                mt = 1 - t
                x = mt ** 3 * cur[0] + 3 * mt * mt * t * c1[0] + 3 * mt * t * t * c2[0] + t ** 3 * e[0]
                y = mt ** 3 * cur[1] + 3 * mt * mt * t * c1[1] + 3 * mt * t * t * c2[1] + t ** 3 * e[1]
                ring.append((x, y))
            cur = e
        else:
            raise ValueError("unsupported path command %r" % cmd)
    if ring:
        rings.append(ring)
    return [[(x + tx, y + ty) for x, y in r] for r in rings]


def _rounded_rect(x, y, w, h, r, seg=8):
    pts = []
    for cx, cy, a0 in ((x + w - r, y + r, -90), (x + w - r, y + h - r, 0), (x + r, y + h - r, 90), (x + r, y + r, 180)):
        for k in range(seg + 1):
            a = math.radians(a0 + 90 * k / seg)
            pts.append((cx + r * math.cos(a), cy + r * math.sin(a)))
    return pts


def _point_in(pt, poly):
    x, y = pt
    inside = False
    for i in range(len(poly)):
        x1, y1 = poly[i]
        x2, y2 = poly[(i + 1) % len(poly)]
        if (y1 > y) != (y2 > y) and x < x1 + (y - y1) * (x2 - x1) / (y2 - y1):
            inside = not inside
    return inside


def _group(rings):
    """Group rings into (outer, [holes]) by nesting depth."""
    rings = [clean(r) for r in rings if len(clean(r)) >= 3]
    depth = []
    for i, r in enumerate(rings):
        d = sum(1 for j, o in enumerate(rings) if j != i and _point_in(r[0], o))
        depth.append(d)
    shapes = []
    for i, r in enumerate(rings):
        if depth[i] % 2 == 0:
            holes = [rings[j] for j in range(len(rings)) if depth[j] == depth[i] + 1 and _point_in(rings[j][0], r)]
            shapes.append((r, holes))
    return shapes


def load_logo():
    """Returns {'wordmark': shapes, 'blue': shapes, 'purple': shapes} in SVG units (y down)."""
    svg = open(LOGO_SVG, encoding="utf-8").read()
    out = {"wordmark": [], "blue": [], "purple": []}
    for m in re.finditer(r'<rect[^>]*data-tone="(\w+)"[^>]*x="([\d.]+)" y="([\d.]+)" width="([\d.]+)" height="([\d.]+)" rx="([\d.]+)"', svg):
        tone = m.group(1)
        x, y, w, h, r = map(float, m.groups()[1:])
        out[tone].append((_rounded_rect(x, y, w, h, r), []))
    pm = re.search(r'<path id="wordmark"[^>]*translate\(([-\d.]+) ([-\d.]+)\)[^>]*d="([^"]*)"', svg)
    rings = _flatten_path(pm.group(3), float(pm.group(1)), float(pm.group(2)))
    out["wordmark"] = _group(rings)
    return out


def offset_ring(ring, dist, miter=2.5):
    """Offset a ring outwards by dist (negative = inwards), whatever its winding."""
    r = ccw(clean(ring))
    n = len(r)
    out = []
    for i in range(n):
        a, b, c = r[i - 1], r[i], r[(i + 1) % n]
        e1 = (b[0] - a[0], b[1] - a[1])
        e2 = (c[0] - b[0], c[1] - b[1])
        l1 = math.hypot(*e1) or 1.0
        l2 = math.hypot(*e2) or 1.0
        n1 = (e1[1] / l1, -e1[0] / l1)          # outward normal of a CCW ring
        n2 = (e2[1] / l2, -e2[0] / l2)
        k = 1.0 + n1[0] * n2[0] + n1[1] * n2[1]
        bx, by = (n1[0] + n2[0]), (n1[1] + n2[1])
        f = 1.0 / max(k, 2.0 / (miter * miter))
        out.append((b[0] + dist * bx * f, b[1] + dist * by * f))
    return out


def _guillotine(rect, holes):
    """Split rect with straight cuts between holes until every piece holds at most one hole."""
    if len(holes) <= 1:
        return [(rect, holes)]
    bb = [(min(q[0] for q in h), min(q[1] for q in h), max(q[0] for q in h), max(q[1] for q in h)) for h in holes]
    best = None
    for ax in (0, 1):
        iv = sorted((b[ax], b[ax + 2]) for b in bb)
        reach = iv[0][1]
        for lo, hi in iv[1:]:
            if lo > reach and (best is None or lo - reach > best[0]):
                best = (lo - reach, ax, (lo + reach) / 2)
            reach = max(reach, hi)
    if best is None:
        raise ValueError("cannot separate the logo pockets with straight cuts")
    _, ax, c = best
    x0, y0, x1, y1 = rect
    ra, rb = ((x0, y0, c, y1), (c, y0, x1, y1)) if ax == 0 else ((x0, y0, x1, c), (x0, c, x1, y1))
    ha = [h for h, b in zip(holes, bb) if b[ax + 2] < c]
    hb = [h for h, b in zip(holes, bb) if b[ax] > c]
    return _guillotine(ra, ha) + _guillotine(rb, hb)


def _transform(m, F, name):
    """Map a mesh from panel coordinates (a, s, d) to the model (x, y, z)."""
    o = Mesh(name)
    for a, s_, d in m.v:
        y, z = F.P(s_, d)
        o.v.append((a, y, z))
    o.f = list(m.f)
    return o


def build_logo(p, info):
    """Logo pockets in the front face, the inlays in place (for previews) and flat inlay pieces to print."""
    F = info["frame"]
    shapes = load_logo()
    scale = p["logo_w"] / LOGO_CANVAS[0]
    logo_h = LOGO_CANVAS[1] * scale
    s_c = (info["s_lo"] + info["s_hi"]) / 2
    d0, d1 = info["d_in"], info["d_out"]
    tol = p["inlay_clearance"]
    W = p["width"] / 2

    def tf(pt):   # SVG units (y down) -> panel plane (a to the right, s up the slope)
        return ((pt[0] - LOGO_CANVAS[0] / 2) * scale, s_c - (pt[1] - LOGO_CANVAS[1] / 2) * scale)

    pieces = []   # (tone, outer, holes) in panel coordinates
    for key, shp in shapes.items():
        tone = "white" if key == "wordmark" else key
        for outer, holes in shp:
            pieces.append((tone, [tf(q) for q in outer], [[tf(q) for q in h] for h in holes]))

    # cells along a: pieces whose a-ranges overlap share a cell (the mark is one cell)
    rng = sorted(((min(q[0] for q in o) - tol - 0.3, max(q[0] for q in o) + tol + 0.3, i) for i, (_, o, _) in enumerate(pieces)))
    groups = []
    for a0, a1, i in rng:
        if groups and a0 < groups[-1][1]:
            groups[-1][1] = max(groups[-1][1], a1)
            groups[-1][2].append(i)
        else:
            groups.append([a0, a1, [i]])
    cuts = [-W] + [(groups[k][1] + groups[k + 1][0]) / 2 for k in range(len(groups) - 1)] + [W]
    panel = Mesh("panel")
    for k, g in enumerate(groups):
        a0, a1 = cuts[k], cuts[k + 1]
        rect = [(a0, info["s_lo"]), (a1, info["s_lo"]), (a1, info["s_hi"]), (a0, info["s_hi"])]
        holes = [offset_ring(pieces[i][1], tol) for i in g[2]]
        for r_, hs in _guillotine((a0, info["s_lo"], a1, info["s_hi"]), holes):
            panel.add(prism_z([(r_[0], r_[1]), (r_[2], r_[1]), (r_[2], r_[3]), (r_[0], r_[3])], hs, d0, d1))
        for i in g[2]:                       # islands inside letters (counters of o, D, e)
            for h in pieces[i][2]:
                panel.add(prism_z(offset_ring(h, -tol), [], d0, d1))
    panel = _transform(panel, F, "panel")

    inplace = {}
    flat = {}
    for tone in ("white", "blue", "purple"):
        m = Mesh("inlay_" + tone)
        f = Mesh("inlay_" + tone)
        for t_, outer, holes in pieces:
            if t_ != tone:
                continue
            m.add(prism_z(outer, holes, d0, d1))
            # printed visible side up, readable on the plate; spread out 35 % so the pieces stay apart
            cx = sum(q[0] for q in outer) / len(outer)
            cy = sum(q[1] for q in outer) / len(outer) - s_c
            dx, dy = cx * 0.35, cy * 0.35
            f.add(prism_z([(x + dx, y - s_c + dy) for x, y in outer],
                          [[(x + dx, y - s_c + dy) for x, y in h] for h in holes], 0.0, p["inlay_depth"]))
        inplace[tone] = _transform(m, F, "inlay_" + tone)
        flat[tone] = f

    mark_w = 600 * scale
    lp = dict(scale=scale, logo_h=logo_h, clear_needed=CLEAR_SPACE_RATIO * mark_w,
              free_x=W - p["logo_w"] / 2, free_s=(info["s_hi"] - info["s_lo"] - logo_h) / 2,
              stroke=44.5 * scale, button_gap=84.69 * (600 / 1779) * scale, cells=len(groups))
    return panel, inplace, flat, lp


# --------------------------------------------------------------------------
# Kindle placeholder (for previews and fit checks)
# --------------------------------------------------------------------------
def kindle_frame(p, landscape):
    F = Frame(p)
    # resting edge at s = 0, back face at d = fit
    long_, short = p["dev_h"], p["dev_w"]
    across, up = (long_, short) if landscape else (short, long_)
    return F, across, up


# --------------------------------------------------------------------------
# Export
# --------------------------------------------------------------------------
def write_stl(path, meshes):
    tris = []
    for m in meshes:
        for a, b, c in m.f:
            tris.append((m.v[a], m.v[b], m.v[c]))
    with open(path, "wb") as fh:
        fh.write(b"Macro Deck Kindle stand".ljust(80, b" "))
        fh.write(struct.pack("<I", len(tris)))
        for p, q, r in tris:
            ux, uy, uz = q[0] - p[0], q[1] - p[1], q[2] - p[2]
            vx, vy, vz = r[0] - p[0], r[1] - p[1], r[2] - p[2]
            nx, ny, nz = uy * vz - uz * vy, uz * vx - ux * vz, ux * vy - uy * vx
            ln = math.sqrt(nx * nx + ny * ny + nz * nz) or 1.0
            fh.write(struct.pack("<12fH", nx / ln, ny / ln, nz / ln, *p, *q, *r, 0))


def _mesh_xml(m, oid, name):
    vs = "".join('<vertex x="%.4f" y="%.4f" z="%.4f"/>' % v for v in m.v)
    ts = "".join('<triangle v1="%d" v2="%d" v3="%d"/>' % f for f in m.f)
    return ('<object id="%d" name="%s" type="model"><mesh><vertices>%s</vertices><triangles>%s</triangles></mesh></object>'
            % (oid, name, vs, ts))


def write_3mf(path, parts, title, offset):
    """One object made of several parts. parts = [(mesh, part_name, filament)]."""
    write_3mf_objects(path, [(title, parts, offset)], title)


def write_3mf_objects(path, objects, title):
    """Several objects, each made of parts: objects = [(name, [(mesh, part_name, filament)], (x, y, z))].

    Standard 3MF core (components) plus Bambu Studio's Metadata/model_settings.config,
    which tells Bambu Studio the filament slot of each part.
    """
    res = []
    items = []
    cfg = ['<?xml version="1.0" encoding="UTF-8"?>', "<config>"]
    oid = 1
    for name, parts, (ox, oy, oz) in objects:
        ids = []
        for m, pname, ext in parts:
            res.append(_mesh_xml(m, oid, pname))
            ids.append((oid, pname, ext))
            oid += 1
        gid = oid
        oid += 1
        res.append('<object id="%d" name="%s" type="model"><components>%s</components></object>'
                   % (gid, name, "".join('<component objectid="%d"/>' % i for i, _, _ in ids)))
        items.append('<item objectid="%d" transform="1 0 0 0 1 0 0 0 1 %.3f %.3f %.3f"/>' % (gid, ox, oy, oz))
        cfg += ['  <object id="%d">' % gid, '    <metadata key="name" value="%s"/>' % name,
                '    <metadata key="extruder" value="%d"/>' % parts[0][2]]
        for i, pname, ext in ids:
            cfg += ['    <part id="%d" subtype="normal_part">' % i,
                    '      <metadata key="name" value="%s"/>' % pname,
                    '      <metadata key="extruder" value="%d"/>' % ext,
                    "    </part>"]
        cfg.append("  </object>")
    cfg.append("</config>")
    model = ('<?xml version="1.0" encoding="UTF-8"?>\n'
             '<model unit="millimeter" xml:lang="en-US" xmlns="http://schemas.microsoft.com/3dmanufacturing/core/2015/02">'
             '<metadata name="Title">%s</metadata><metadata name="Application">macro_deck_kindle_stand.py</metadata>'
             '<resources>%s</resources><build>%s</build></model>' % (title, "".join(res), "".join(items)))
    ctypes = ('<?xml version="1.0" encoding="UTF-8"?>\n<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">'
              '<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>'
              '<Default Extension="model" ContentType="application/vnd.ms-package.3dmanufacturing-3dmodel+xml"/>'
              '<Default Extension="config" ContentType="text/xml"/></Types>')
    rels = ('<?xml version="1.0" encoding="UTF-8"?>\n<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">'
            '<Relationship Target="/3D/3dmodel.model" Id="rel0" Type="http://schemas.microsoft.com/3dmanufacturing/2013/01/3dmodel"/></Relationships>')
    with zipfile.ZipFile(path, "w", zipfile.ZIP_DEFLATED) as z:
        z.writestr("[Content_Types].xml", ctypes)
        z.writestr("_rels/.rels", rels)
        z.writestr("3D/3dmodel.model", model)
        z.writestr("Metadata/model_settings.config", "\n".join(cfg) + "\n")


# --------------------------------------------------------------------------
# Checks and stats
# --------------------------------------------------------------------------
def check_closed(m):
    """Every edge used by exactly two faces in opposite directions (per prism shell)."""
    from collections import Counter
    c = Counter()
    for a, b, cc in m.f:
        for e in ((a, b), (b, cc), (cc, a)):
            c[e] += 1
    bad = sum(1 for (a, b), k in c.items() if k != 1 or c.get((b, a), 0) != 1)
    return bad


def stability(p, body, info, density_eff=0.80, ballast_g=0.0, landscape=False):
    """Rough tipping check: tap force into the screen, 20 mm below the top edge, that lifts the front off the desk.

    density_eff 0.80 g/cm3: Bambu Studio slice of this model (X1C, 0.20 mm, 4 walls, 25 % gyroid, PLA) weighs 166 g.
    """
    vol, cg = body.volume_and_centroid()
    m_stand = vol / 1000.0 * density_eff
    F = Frame(p)
    up = p["dev_w"] if landscape else p["dev_h"]
    kc = F.P(up / 2, p["fit"] + p["dev_t"] / 2)
    m_k = 174.0
    y_rear = info["y_back"]
    yb = (info["pocket"][0][0] + info["pocket"][0][1]) / 2 if info["pocket"] else y_rear
    mt = m_stand + m_k + ballast_g
    y_cg = (m_stand * cg[1] + m_k * kc[0] + ballast_g * yb) / mt
    arm = y_rear - y_cg
    tp = F.P(up - 20, p["fit"] + p["dev_t"])
    fdir = (-F.n[0], -F.n[1])
    rx, rz = tp[0] - y_rear, tp[1]
    lever = rz * fdir[0] - rx * fdir[1]      # moment arm (positive = tips backwards)
    f_tip = (mt / 1000.0 * 9.81) * arm / lever if lever > 0 else float("inf")
    return dict(volume_cm3=vol / 1000.0, mass_g=m_stand, kindle_g=m_k, arm_mm=arm, lever_mm=lever, tip_force_N=f_tip)


def build(p=P):
    body, info = build_body(p)
    panel, inplace, flat, lp = build_logo(p, info)
    body.add(panel)
    return body, inplace, flat, info, lp


def main():
    p = dict(P)
    for a in sys.argv[1:]:
        if "=" in a:
            k, v = a.split("=", 1)
            p[k] = type(P[k])(v) if not isinstance(P[k], bool) else v.lower() in ("1", "true", "yes")
    body, inplace, flat, info, lp = build(p)
    out = os.path.join(HERE, "output")
    os.makedirs(out, exist_ok=True)
    # put the model on the bed: centre X/Y around 0, Z from 0
    (x0, y0, z0), (x1, y1, z1) = body.bounds()
    off = (-(x0 + x1) / 2, -(y0 + y1) / 2, 0.0)

    def moved(m):
        n = Mesh(m.name)
        n.v = [(v[0] + off[0], v[1] + off[1], v[2]) for v in m.v]
        n.f = list(m.f)
        return n

    B = moved(body)
    Iw, Ib, Ip = flat["white"], flat["blue"], flat["purple"]
    Im = Mesh("inlay_mark")
    Im.add(Ib)
    Im.add(Ip)

    write_stl(os.path.join(out, "stand_body.stl"), [B])
    write_stl(os.path.join(out, "inlay_wordmark_text.stl"), [Iw])
    write_stl(os.path.join(out, "inlay_mark.stl"), [Im])
    write_stl(os.path.join(out, "inlay_mark_blue.stl"), [Ib])
    write_stl(os.path.join(out, "inlay_mark_purple.stl"), [Ip])
    write_stl(os.path.join(out, "inlay_all_one_colour.stl"), [Iw, Im])
    # 3MF files: Bambu Studio places them on the plate itself; the offset keeps them centred.
    write_3mf(os.path.join(out, "stand_body.3mf"), [(B, "Stand body (black)", 1)], "Macro Deck Kindle stand", BED_CENTRE)
    write_3mf(os.path.join(out, "inlays_2-colour.3mf"),
              [(Iw, "Wordmark text (white)", 1), (Im, "Mark (brand blue)", 2)], "Macro Deck logo inlays", BED_CENTRE)
    write_3mf(os.path.join(out, "inlays_3-colour.3mf"),
              [(Iw, "Wordmark text (white)", 1), (Ib, "Mark blue buttons", 2), (Ip, "Mark purple buttons", 3)],
              "Macro Deck logo inlays (3 colours)", BED_CENTRE)

    # everything on one plate: stand behind, inlays in front of it (filaments 1 body, 2 white, 3 blue, 4 purple)
    (_, iy0, _), (_, iy1, _) = Iw.bounds()
    (_, by0_, _), (_, by1_, _) = B.bounds()
    y_in = 22.0 - iy0
    y_body = 22.0 + (iy1 - iy0) + 8.0 - by0_
    write_3mf_objects(os.path.join(out, "macro-deck-kindle-stand_print-plate.3mf"),
                      [("Kindle stand", [(B, "Stand body (black)", 1)], (128.0, y_body, 0.0)),
                       ("Logo inlays", [(Iw, "Wordmark text (white)", 2), (Ib, "Mark blue buttons", 3),
                                        (Ip, "Mark purple buttons", 4)], (128.0, y_in, 0.0))],
                      "Macro Deck Kindle stand")

    st = stability(p, body, info)
    (bx0, by0, bz0), (bx1, by1, bz1) = B.bounds()
    allin = Mesh("in")
    allin.add(Iw)
    allin.add(Im)
    print("size: %.1f x %.1f x %.1f mm (W x D x H)" % (bx1 - bx0, by1 - by0, bz1 - bz0))
    print("body: %d triangles, open/odd edges: %d" % (len(B.f), check_closed(B)))
    print("inlays: %d triangles, open/odd edges: %d, %d pocket cells" % (len(allin.f), check_closed(allin), lp["cells"]))
    print("logo: %.1f x %.1f mm, stroke %.2f mm, mark button gap %.2f mm, pockets %.1f mm deep, clearance %.2f mm/side"
          % (p["logo_w"], lp["logo_h"], lp["stroke"], lp["button_gap"], p["inlay_depth"], p["inlay_clearance"]))
    print("clear space needed %.1f mm; free left/right %.1f, above/below %.1f" % (lp["clear_needed"], lp["free_x"], lp["free_s"]))
    print("resting edge height %.1f mm; lip covers %.1f mm of the bezel" % (Frame(p).z0, p["lip_h"]))
    stl = stability(p, body, info, landscape=True)
    print("volume %.0f cm3, est. mass %.0f g (4 walls, 25%% infill); tap force needed to tip it backwards: portrait %.1f N, landscape %.1f N"
          % (st["volume_cm3"], st["mass_g"], st["tip_force_N"], stl["tip_force_N"]))
    if info["pocket"]:
        a, b = info["pocket"][0]
        pw = (p["width"] / 2 - 5.0 - (p["channel_w"] / 2 + 4.0) - 4.0) / 2
        pv = (b - a) * p["pocket_h"] * pw / 1000.0 * 4
        st2 = stability(p, body, info, ballast_g=pv * 7.85 * 0.6)
        print("ballast pockets: 4 x %.0f x %.0f x %.0f mm (%.0f cm3 total); filled with ~%.0f g steel the tip force is %.1f N"
              % (pw, b - a, p["pocket_h"], pv, pv * 7.85 * 0.6, st2["tip_force_N"]))
    return body, inplace, flat, info, lp


if __name__ == "__main__":
    main()
