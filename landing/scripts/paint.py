"""Repaint an image as brush strokes for the landing page.

Usage: python3 paint.py SOURCE OUTPUT [--crop 16:9 --focus 0.5,0.62]
                         [--export-width 1600] [--quality 75] [--seed 7]

Stroke-based rendering with Pillow and NumPy, no image model:
  1. crop to the shape the page shows, then resize to a 2400px working width
  2. soften color: 5% less saturation, stretch brightness to the full range,
     lift the darks, mix in 10% warm paper tone
  3. lay down a blurred underpainting
  4. paint four passes of short curved strokes, broad to fine; each stroke
     takes its color from the image at that spot with a small random shift,
     runs along edges and drifts roughly level in flat areas; finer passes
     go where the canvas still differs most from the image
  5. add bristle streaks, a faint canvas weave and grain, then sharpen
  6. scale to the export width and save a progressive JPEG

The landing page sources are Utagawa Hiroshige prints from the Art Institute
of Chicago (public domain, CC0 images), fetched at 1686px from
https://www.artic.edu/iiif/2/<image_id>/full/1686,/0/default.jpg
  mishima   c047003a-949c-a581-7c5a-2c415e8cac75  --export-width 1600
  mitsuke   2920ee93-7e74-393e-c270-d58847eb9af7  --crop 16:9 --focus 0.5,0.62 --export-width 2400
  hamamatsu cef4e5df-a749-090b-b897-7d5f40654685  --crop 16:9 --focus 0.5,0.3 --export-width 2400
each first trimmed 3 to 5% on every side to drop the paper margin.
"""

import argparse
import math

import numpy as np
from PIL import Image, ImageDraw, ImageFilter

WORK_WIDTH = 2400
PAPER = np.array([236, 227, 207], dtype=np.float32)  # washi, the site's ink color
PASSES = [(64, 2600), (34, 7000), (17, 16000), (9, 22000)]


def prepare(img):
    a = np.asarray(img, dtype=np.float32) / 255.0
    gray = a.mean(axis=2, keepdims=True)
    a = gray + (a - gray) * 0.95
    lum = a.mean(axis=2)
    lo, hi = np.percentile(lum, [0.5, 99.5])
    a = np.clip((a - lo) / max(hi - lo, 1e-6), 0, 1)
    a = 0.07 + 0.93 * a
    a = a * 0.9 + (PAPER / 255.0) * 0.1
    return np.clip(a * 255, 0, 255)


def flow_field(ref, size):
    lum = Image.fromarray(ref.mean(axis=2).astype(np.uint8)).filter(ImageFilter.GaussianBlur(max(1.0, size / 6)))
    l = np.asarray(lum, dtype=np.float32)
    gx = np.zeros_like(l)
    gy = np.zeros_like(l)
    gx[:, 1:-1] = l[:, 2:] - l[:, :-2]
    gy[1:-1, :] = l[2:, :] - l[:-2, :]
    return gx, gy, np.hypot(gx, gy)


def stroke_points(x, y, length, gx, gy, mag, rng, edge_level):
    h, w = mag.shape
    points = [(x, y)]
    angle = None
    steps = 6
    for _ in range(steps):
        ix, iy = int(min(max(x, 0), w - 1)), int(min(max(y, 0), h - 1))
        if mag[iy, ix] > edge_level:
            a = math.atan2(gx[iy, ix], -gy[iy, ix])  # along the edge
        else:
            a = rng.normal(0, 0.22)  # roughly level
        if angle is not None and math.cos(a - angle) < 0:
            a += math.pi  # keep the stroke going the same way
        if angle is not None:
            # bend gently so the stroke curves instead of zigzagging
            a = angle + max(-0.3, min(0.3, math.atan2(math.sin(a - angle), math.cos(a - angle))))
        angle = a
        x += math.cos(a) * length / steps
        y += math.sin(a) * length / steps
        points.append((x, y))
    return points


def crop_to(img, ratio, focus):
    w, h = img.size
    rw, rh = ratio
    fx, fy = focus
    if w / h > rw / rh:
        cw, ch = round(h * rw / rh), h
    else:
        cw, ch = w, round(w * rh / rw)
    left = round(min(max(fx * w - cw / 2, 0), w - cw))
    top = round(min(max(fy * h - ch / 2, 0), h - ch))
    return img.crop((left, top, left + cw, top + ch))


def paint(src, rng):
    w, h = src.size
    src = src.resize((WORK_WIDTH, round(h * WORK_WIDTH / w)), Image.LANCZOS)
    ref = prepare(src)
    h, w = ref.shape[:2]
    canvas = Image.fromarray(ref.astype(np.uint8)).filter(ImageFilter.GaussianBlur(28))

    for size, count in PASSES:
        gx, gy, mag = flow_field(ref, size)
        edge_level = np.percentile(mag, 70)
        blur_ref = np.asarray(Image.fromarray(ref.astype(np.uint8)).filter(ImageFilter.GaussianBlur(size / 4)), dtype=np.float32)
        error = np.abs(np.asarray(canvas, dtype=np.float32) - blur_ref).sum(axis=2)
        weight = (error + error.mean() * 0.8).ravel()
        idx = rng.choice(weight.size, size=count, p=weight / weight.sum())
        ys, xs = np.divmod(idx, w)
        draw = ImageDraw.Draw(canvas, "RGBA")
        width = max(2, int(size * 0.34))
        alpha = int(np.interp(size, [9, 64], [165, 225]))
        for x, y in zip(xs + rng.uniform(-0.5, 0.5, count), ys + rng.uniform(-0.5, 0.5, count)):
            color = ref[int(y), int(x)] * rng.uniform(0.96, 1.04) + rng.normal(0, 4, 3)
            color = tuple(int(c) for c in np.clip(color, 0, 255))
            pts = stroke_points(x, y, size * rng.uniform(2.0, 3.5), gx, gy, mag, rng, edge_level)
            draw.line(pts, fill=color + (alpha,), width=width, joint="curve")
            # a thinner, lighter streak inside the stroke reads as bristles
            draw.line(pts[1:-1], fill=tuple(min(255, c + 6) for c in color) + (45,), width=max(1, width // 3))
    return texture(canvas, rng)


def texture(canvas, rng):
    a = np.asarray(canvas, dtype=np.float32)
    h, w = a.shape[:2]
    streaks = Image.fromarray((rng.normal(128, 40, (h, w))).clip(0, 255).astype(np.uint8))
    streaks = np.asarray(streaks.filter(ImageFilter.BoxBlur(1)).resize((w // 6, h)).resize((w, h), Image.BILINEAR), dtype=np.float32)
    yy, xx = np.mgrid[0:h, 0:w]
    weave = np.sin(xx * 2 * np.pi / 6.0) * np.sin(yy * 2 * np.pi / 6.0)
    grain = rng.normal(0, 1, (h, w))
    mod = 1 + (streaks - 128) / 128 * 0.035 + weave * 0.012 + grain * 0.015
    a = np.clip(a * mod[..., None], 0, 255).astype(np.uint8)
    return Image.fromarray(a).filter(ImageFilter.UnsharpMask(radius=1.2, percent=40, threshold=2))


def main():
    parser = argparse.ArgumentParser(description=__doc__.split("\n")[0])
    parser.add_argument("source")
    parser.add_argument("output")
    parser.add_argument("--crop", help="aspect ratio to cut before painting, e.g. 16:9")
    parser.add_argument("--focus", default="0.5,0.5", help="center of the crop as x,y fractions")
    parser.add_argument("--export-width", type=int, default=1600)
    parser.add_argument("--quality", type=int, default=75)
    parser.add_argument("--seed", type=int, default=7)
    args = parser.parse_args()
    rng = np.random.default_rng(args.seed)
    source = Image.open(args.source).convert("RGB")
    if args.crop:
        rw, rh = (float(v) for v in args.crop.split(":"))
        fx, fy = (float(v) for v in args.focus.split(","))
        source = crop_to(source, (rw, rh), (fx, fy))
    painted = paint(source, rng)
    w, h = painted.size
    painted = painted.resize((args.export_width, round(h * args.export_width / w)), Image.LANCZOS)
    painted.save(args.output, "JPEG", quality=args.quality, optimize=True, progressive=True)


if __name__ == "__main__":
    main()
