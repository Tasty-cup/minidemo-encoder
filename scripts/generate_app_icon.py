#!/usr/bin/env python3
"""Build the monochrome Demo Studio Windows icon from the UI's vector mark.

Requires Pillow only to regenerate assets/app.ico; regular Go builds consume
the precompiled .syso and do not need Python or Pillow.
"""
from __future__ import annotations

from pathlib import Path
from PIL import Image, ImageDraw

ROOT = Path(__file__).resolve().parents[1]
DEST = ROOT / "cmd" / "demo-manager-gui" / "resources" / "demo-studio.ico"
FAVICON = ROOT / "internal" / "demomanager" / "gui" / "assets" / "favicon.ico"
SCALE = 16  # 64 x 16 = 1024px, then downsample to each ICO resolution
DARK = (11, 11, 11, 255)
LIGHT = (244, 244, 244, 255)
INK = (17, 17, 17, 255)


def bezier(p0, p1, p2, p3, count=36):
    points = []
    for step in range(count + 1):
        t = step / count
        mt = 1.0 - t
        x = (mt**3 * p0[0] + 3 * mt**2 * t * p1[0] +
             3 * mt * t * t * p2[0] + t**3 * p3[0])
        y = (mt**3 * p0[1] + 3 * mt**2 * t * p1[1] +
             3 * mt * t * t * p2[1] + t**3 * p3[1])
        points.append((round(x * SCALE), round(y * SCALE)))
    return points


def point(x, y):
    return round(x * SCALE), round(y * SCALE)


def stroke(draw, points, width, color=INK):
    px = round(width * SCALE)
    draw.line(points, fill=color, width=px, joint="curve")
    radius = px / 2
    for x, y in (points[0], points[-1]):
        draw.ellipse((round(x - radius), round(y - radius),
                      round(x + radius), round(y + radius)), fill=color)


def make_mark():
    canvas = Image.new("RGBA", (64 * SCALE, 64 * SCALE), (0, 0, 0, 0))
    draw = ImageDraw.Draw(canvas)
    draw.rounded_rectangle((point(0, 0), point(64, 64)),
                           radius=12 * SCALE, fill=DARK)
    draw.rounded_rectangle((point(5, 5), point(59, 59)),
                           radius=8 * SCALE, fill=LIGHT)

    # D, faithful to assets/icon.svg's M17 19 ... path.
    d = [point(17, 19), point(25, 19)]
    d += bezier((25, 19), (33, 19), (37, 24), (37, 32))
    d += bezier((37, 32), (37, 40), (33, 45), (25, 45))
    d += [point(17, 45), point(17, 19)]
    stroke(draw, d, 5)

    # S: the original SVG's curved line.
    s = [point(48, 20), point(42, 20)]
    s += bezier((42, 20), (37, 20), (35, 23), (35, 26))
    s += bezier((35, 26), (35, 29), (38, 31), (42, 32))
    s += bezier((42, 32), (46, 33), (49, 35), (49, 39))
    s += bezier((49, 39), (49, 43), (46, 45), (40, 45))
    s += [point(35, 45)]
    stroke(draw, s, 4.5)
    return canvas


def main():
    DEST.parent.mkdir(parents=True, exist_ok=True)
    FAVICON.parent.mkdir(parents=True, exist_ok=True)
    image = make_mark()
    sizes = [(i, i) for i in (16, 20, 24, 32, 40, 48, 64, 96, 128, 256)]
    image.save(DEST, format="ICO", sizes=sizes, bitmap_format="png")
    FAVICON.write_bytes(DEST.read_bytes())
    print(f"{DEST} ({DEST.stat().st_size} bytes, {len(sizes)} icon sizes)")


if __name__ == "__main__":
    main()
