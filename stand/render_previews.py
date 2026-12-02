#!/usr/bin/env python3
"""Preview renderer for the Macro Deck Kindle stand (pure Python, no packages).

    python3 render_previews.py      # writes previews/*.png (uses ImageMagick `magick` for PPM -> PNG)

A flat-shaded z-buffer rasteriser with a Kindle-sized placeholder (160 x 113 x 8.7 mm,
approximate bezels and a sample deck on the screen) and a micro-USB plug and cable.
"""

import math
import os
import subprocess
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import macro_deck_kindle_stand as S  # noqa: E402

HERE = os.path.dirname(os.path.abspath(__file__))
OUT = os.path.join(HERE, "previews")


def hexc(h):
    h = h.lstrip("#")
    return tuple(int(h[i:i + 2], 16) / 255.0 for i in (0, 2, 4))


C_BODY = hexc("#3a3a3c")
C_WHITE = hexc("#f2f2f2")
C_BLUE = hexc("#2196f3")
C_PURPLE = hexc("#a877f7")
C_KINDLE = hexc("#1f1f20")
C_INK = hexc("#dcdbd3")
C_INK_DARK = hexc("#3b3b3b")
C_INK_MID = hexc("#8d8d8a")
C_CABLE = hexc("#151515")
C_GROUND = hexc("#ececef")


def tris_of(mesh, col):
    return [((mesh.v[a], mesh.v[b], mesh.v[c]), col) for a, b, c in mesh.f]


def quad(p0, p1, p2, p3, col):
    return [((p0, p1, p2), col), ((p0, p2, p3), col)]


def box(center, ax, ay, az, col):
    """Oriented box: center + half-axis vectors."""
    def pt(i, j, k):
        return tuple(center[n] + i * ax[n] + j * ay[n] + k * az[n] for n in range(3))
    c = {(i, j, k): pt(i, j, k) for i in (-1, 1) for j in (-1, 1) for k in (-1, 1)}
    t = []
    t += quad(c[(1, -1, -1)], c[(1, 1, -1)], c[(1, 1, 1)], c[(1, -1, 1)], col)
    t += quad(c[(-1, -1, -1)], c[(-1, -1, 1)], c[(-1, 1, 1)], c[(-1, 1, -1)], col)
    t += quad(c[(-1, 1, -1)], c[(-1, 1, 1)], c[(1, 1, 1)], c[(1, 1, -1)], col)
    t += quad(c[(-1, -1, -1)], c[(1, -1, -1)], c[(1, -1, 1)], c[(-1, -1, 1)], col)
    t += quad(c[(-1, -1, 1)], c[(1, -1, 1)], c[(1, 1, 1)], c[(-1, 1, 1)], col)
    t += quad(c[(-1, -1, -1)], c[(-1, 1, -1)], c[(1, 1, -1)], c[(1, -1, -1)], col)
    return t


def seg_box(a, b, r, col):
    """Square-section bar from a to b (for the cable)."""
    d = [b[i] - a[i] for i in range(3)]
    ln = math.sqrt(sum(x * x for x in d)) or 1.0
    dn = [x / ln for x in d]
    ref = (0, 0, 1) if abs(dn[2]) < 0.9 else (1, 0, 0)
    u = [dn[1] * ref[2] - dn[2] * ref[1], dn[2] * ref[0] - dn[0] * ref[2], dn[0] * ref[1] - dn[1] * ref[0]]
    lu = math.sqrt(sum(x * x for x in u))
    u = [x / lu * r for x in u]
    v = [dn[1] * u[2] - dn[2] * u[1], dn[2] * u[0] - dn[0] * u[2], dn[0] * u[1] - dn[1] * u[0]]
    lv = math.sqrt(sum(x * x for x in v))
    v = [x / lv * r for x in v]
    c = [(a[i] + b[i]) / 2 for i in range(3)]
    ext = r * 0.999
    h = [x * (ln / 2 + ext) for x in dn]
    return box(c, h, u, v, col)


def kindle(p, landscape, with_cable):
    F = S.Frame(p)
    across, up = (p["dev_h"], p["dev_w"]) if landscape else (p["dev_w"], p["dev_h"])
    d0, d1 = p["fit"], p["fit"] + p["dev_t"]

    def W(a, s, d):
        y, z = F.P(s, d)
        return (a, y, z)

    t = []
    # device body
    c = W(0, up / 2, (d0 + d1) / 2)
    au = (0, F.u[0] * up / 2, F.u[1] * up / 2)
    an = (0, F.n[0] * (d1 - d0) / 2, F.n[1] * (d1 - d0) / 2)
    t += box(c, (across / 2, 0, 0), au, an, C_KINDLE)
    df = d1 + 0.05

    def rect(a0, a1, s0, s1, col, dd=df):
        return quad(W(a0, s0, dd), W(a1, s0, dd), W(a1, s1, dd), W(a0, s1, dd), col)

    # screen: 800 x 600 px, 6" (121.9 x 91.4 mm); bezels approximate (bottom 23, top 15, sides 10.8 mm)
    if landscape:   # device top edge points right
        a0, a1, s0, s1 = -across / 2 + 23, across / 2 - 15, 10.8, 10.8 + 91.4
        cols, rows = 5, 3
    else:
        a0, a1, s0, s1 = -45.7, 45.7, 23.0, 23.0 + 121.9
        cols, rows = 3, 4
    t += rect(a0, a1, s0, s1, C_INK)
    px = 121.9 / 800
    sb = 40 * px                                     # 40 px status bar at the top
    t += rect(a0, a1, s1 - sb, s1, C_INK_DARK, df + 0.05)
    # status bar items: title, battery, clock, rotate and close buttons
    t += rect(a0 + 2, a0 + 22, s1 - sb + 2, s1 - 2, C_INK_MID, df + 0.1)
    for k, w in enumerate((5, 8, 4, 4)):
        x1 = a1 - 2 - k * 10
        t += rect(x1 - w, x1, s1 - sb + 1.6, s1 - 1.6, C_INK_MID, df + 0.1)
    # deck buttons
    gap = 2.2
    gw = (a1 - a0 - gap * (cols + 1)) / cols
    gh = (s1 - sb - s0 - gap * (rows + 1)) / rows
    for i in range(cols):
        for j in range(rows):
            x0 = a0 + gap + i * (gw + gap)
            y0 = s0 + gap + j * (gh + gap)
            t += rect(x0, x0 + gw, y0, y0 + gh, C_INK_DARK, df + 0.05)
            # a light glyph on each button
            t += rect(x0 + gw * 0.33, x0 + gw * 0.67, y0 + gh * 0.33, y0 + gh * 0.67, C_INK_MID, df + 0.1)
    if with_cable and not landscape:
        # straight micro-USB plug in the bottom edge (assumed 12 mm right of centre), cable through the channel
        ax = 12.0
        dm = (d0 + d1) / 2
        pc = W(ax, -9.0, dm)
        t += box(pc, (5.5, 0, 0), (0, F.u[0] * 9, F.u[1] * 9), (0, F.n[0] * 3.6, F.n[1] * 3.6), C_CABLE)
        e = W(ax, -18.0, dm)
        floor = (ax, e[1] - 4.0, p["base_h"] + 1.8)
        mid = (0.0, floor[1], floor[2])
        low = (0.0, floor[1], 1.8)
        out = (0.0, p["tail_back"] + 30, 1.8)
        for a, b in ((e, floor), (floor, mid), (mid, low), (low, out)):
            t += seg_box(a, b, 1.7, C_CABLE)
    return t


# --------------------------------------------------------------------------
# Rasteriser
# --------------------------------------------------------------------------
def look_at(eye, target, up=(0, 0, 1)):
    f = [target[i] - eye[i] for i in range(3)]
    lf = math.sqrt(sum(x * x for x in f))
    f = [x / lf for x in f]
    r = [f[1] * up[2] - f[2] * up[1], f[2] * up[0] - f[0] * up[2], f[0] * up[1] - f[1] * up[0]]
    lr = math.sqrt(sum(x * x for x in r))
    r = [x / lr for x in r]
    u = [r[1] * f[2] - r[2] * f[1], r[2] * f[0] - r[0] * f[2], r[0] * f[1] - r[1] * f[0]]
    return r, u, f


def render(tris, eye, target, fov, w, h, path, lights=None, ortho=None):
    r, u, f = look_at(eye, target)
    lights = lights or [((-0.45, -0.75, 0.55), 0.62), ((0.7, -0.2, 0.45), 0.25), ((0.1, 0.6, 0.8), 0.18)]
    L = []
    for d, k in lights:
        ln = math.sqrt(sum(x * x for x in d))
        L.append(([x / ln for x in d], k))
    zb = [float("inf")] * (w * h)
    img = bytearray(w * h * 3)
    # background: soft vertical gradient
    for y in range(h):
        g = 0.97 - 0.07 * y / h
        row = bytes((int(255 * g), int(255 * g), int(255 * (g + 0.01)))) * w
        img[y * w * 3:(y + 1) * w * 3] = row
    fl = 1.0 / math.tan(math.radians(fov) / 2) * (h / 2)

    def proj(p):
        q = [p[i] - eye[i] for i in range(3)]
        x = q[0] * r[0] + q[1] * r[1] + q[2] * r[2]
        y = q[0] * u[0] + q[1] * u[1] + q[2] * u[2]
        z = q[0] * f[0] + q[1] * f[1] + q[2] * f[2]
        if ortho:
            s = h / ortho
            return (w / 2 + x * s, h / 2 - y * s, z)
        return (w / 2 + x * fl / z, h / 2 - y * fl / z, z)

    for (a, b, c), col in tris:
        ux, uy, uz = b[0] - a[0], b[1] - a[1], b[2] - a[2]
        vx, vy, vz = c[0] - a[0], c[1] - a[1], c[2] - a[2]
        nx, ny, nz = uy * vz - uz * vy, uz * vx - ux * vz, ux * vy - uy * vx
        ln = math.sqrt(nx * nx + ny * ny + nz * nz)
        if ln == 0:
            continue
        nx, ny, nz = nx / ln, ny / ln, nz / ln
        # two-sided: face the camera
        cx = (a[0] + b[0] + c[0]) / 3 - eye[0]
        cy = (a[1] + b[1] + c[1]) / 3 - eye[1]
        cz = (a[2] + b[2] + c[2]) / 3 - eye[2]
        if ortho:
            cx, cy, cz = f
        if nx * cx + ny * cy + nz * cz > 0:
            nx, ny, nz = -nx, -ny, -nz
        sh = 0.30
        for d, k in L:
            dd = nx * d[0] + ny * d[1] + nz * d[2]
            if dd > 0:
                sh += k * dd
        rgb = bytes(min(255, int(255 * col[i] * sh ** 0.9 * 1.05)) for i in range(3))
        P = [proj(a), proj(b), proj(c)]
        if min(p[2] for p in P) <= 1e-3:
            continue
        (x0, y0, z0), (x1, y1, z1), (x2, y2, z2) = P
        den = (x1 - x0) * (y2 - y0) - (x2 - x0) * (y1 - y0)
        if abs(den) < 1e-9:
            continue
        # depth plane in screen space (1/z is linear)
        iz0, iz1, iz2 = 1 / z0, 1 / z1, 1 / z2
        A = ((iz1 - iz0) * (y2 - y0) - (iz2 - iz0) * (y1 - y0)) / den
        B = ((iz2 - iz0) * (x1 - x0) - (iz1 - iz0) * (x2 - x0)) / den
        ymin = max(0, int(math.ceil(min(y0, y1, y2) - 0.5)))
        ymax = min(h - 1, int(math.floor(max(y0, y1, y2) - 0.5)))
        edges = ((x0, y0, x1, y1), (x1, y1, x2, y2), (x2, y2, x0, y0))
        for yy in range(ymin, ymax + 1):
            sy = yy + 0.5
            xs = []
            for ex0, ey0, ex1, ey1 in edges:
                if (ey0 <= sy < ey1) or (ey1 <= sy < ey0):
                    xs.append(ex0 + (sy - ey0) * (ex1 - ex0) / (ey1 - ey0))
            if len(xs) < 2:
                continue
            xa, xb = min(xs), max(xs)
            xi0 = max(0, int(math.ceil(xa - 0.5)))
            xi1 = min(w - 1, int(math.floor(xb - 0.5)))
            if xi1 < xi0:
                continue
            base = yy * w
            izr = iz0 + A * (xi0 + 0.5 - x0) + B * (sy - y0)
            for xx in range(xi0, xi1 + 1):
                zz = 1.0 / izr if izr > 0 else float("inf")
                k = base + xx
                if zz < zb[k] - 1e-6 * zz:
                    zb[k] = zz
                    img[k * 3:k * 3 + 3] = rgb
                izr += A
    ppm = path + ".ppm"
    with open(ppm, "wb") as fh:
        fh.write(b"P6 %d %d 255\n" % (w, h))
        fh.write(img)
    subprocess.run(["magick", ppm, "-resize", "50%", path], check=True)
    os.remove(ppm)


def ground(x0, x1, y0, y1):
    return quad((x0, y0, -0.01), (x1, y0, -0.01), (x1, y1, -0.01), (x0, y1, -0.01), C_GROUND)


def main():
    os.makedirs(OUT, exist_ok=True)
    p = dict(S.P)
    body, inplace, flat, info, lp = S.build(p)
    F = info["frame"]
    stand = tris_of(body, C_BODY)
    logo = tris_of(inplace["white"], C_WHITE) + tris_of(inplace["blue"], C_BLUE) + tris_of(inplace["purple"], C_PURPLE)
    g = ground(-400, 400, -300, 500)
    W, H = 2400, 1600
    only = sys.argv[1:] or ["portrait", "landscape", "side", "rear", "logo", "stand", "inlays"]
    s_c = (info["s_lo"] + info["s_hi"]) / 2
    cy, cz = F.P(s_c, info["d_out"])

    if "portrait" in only:
        render(g + stand + logo + kindle(p, False, True), (-230, -330, 190), (0, 10, 70), 30, W, H,
               os.path.join(OUT, "01_portrait.png"))
    if "landscape" in only:
        render(g + stand + logo + kindle(p, True, False), (210, -340, 170), (0, 5, 50), 30, W, H,
               os.path.join(OUT, "02_landscape.png"))
    if "side" in only:
        render(g + stand + logo + kindle(p, False, True), (-600, 10, 75), (0, 10, 75), 30, W, H,
               os.path.join(OUT, "03_side_profile.png"), ortho=230)
    if "rear" in only:
        render(stand + logo, (170, 330, -170), (0, 20, 20), 30, W, H, os.path.join(OUT, "04_underside_rear.png"),
               lights=[((0.4, 0.8, -0.6), 0.6), ((-0.6, 0.3, -0.4), 0.3), ((0, -0.5, 0.8), 0.15)])
    if "logo" in only:
        e = (-35, cy + F.n[0] * 150, cz + F.n[1] * 150 + 10)
        render(g + stand + logo, e, (0, cy, cz), 30, W, H, os.path.join(OUT, "05_front_logo_inlays.png"))
    if "stand" in only:
        render(g + stand, (-210, -260, 170), (0, 0, 40), 30, W, H, os.path.join(OUT, "06_stand_pockets_empty.png"))
    if "inlays" in only:
        def lift(m, col):
            return [(tuple((v[0], v[1], v[2]) for v in tri), c) for tri, c in tris_of(m, col)]
        pieces = lift(flat["white"], C_WHITE) + lift(flat["blue"], C_BLUE) + lift(flat["purple"], C_PURPLE)
        plate = quad((-70, -30, -0.01), (70, -30, -0.01), (70, 30, -0.01), (-70, 30, -0.01), hexc("#2b2b2e"))
        render(plate + pieces, (0, -95, 120), (0, 0, 0), 30, W, H, os.path.join(OUT, "07_inlay_pieces_print_plate.png"))

if __name__ == "__main__":
    main()
