#!/usr/bin/env python3
"""Makes the art of the Trail (web/static/trail) from free sources, once; the app only ships the result.

    python3 tools/trail/art.py CACHE_DIR [sky|ground|boughs|leaves|mountains ...]

The jobs named canyon_* make the art of the canyon (web/static/canyon) and are run by name.

Needs numpy, Pillow and curl. Photographs are CC0 from polyhaven.com. The mountains are rendered here from Terrain Tiles
of Glacier National Park, which are U.S. Geological Survey data in the public domain.

Pictures that go round the walker are laid out by bearing: the left edge is straight ahead at the start (-z), and it
grows clockwise. SUN is where the light comes from in all of them; web/static/trail-looks.js knows where the sun is.
"""
import json
import math
import subprocess
import sys
from pathlib import Path

import numpy as np
from PIL import Image, ImageFilter

OUT = Path(__file__).resolve().parents[2] / "web/static/trail"
CACHE = Path(sys.argv[1]) if len(sys.argv) > 1 else sys.exit(__doc__)
SUN = (75.0, 15.0)  # bearing and height, degrees
rng = np.random.default_rng(7)


def fetch(url, name):
    path = CACHE / name
    if not path.exists():
        path.parent.mkdir(parents=True, exist_ok=True)
        part = path.with_suffix(".part")
        subprocess.run(["curl", "-fsS", "--retry", "3", "-A", "generic-client", "-o", part, url], check=True)
        part.rename(path)
    return path


def haven(asset, *keys):
    files = json.loads(fetch(f"https://api.polyhaven.com/files/{asset}", f"{asset}.json").read_text())
    for key in keys:
        files = files[key]
    return fetch(files["url"], f"{asset}-{'-'.join(keys)}.{files['url'].rsplit('.', 1)[1]}")


def save(im, name, quality, out=OUT):
    out.mkdir(parents=True, exist_ok=True)
    im.save(out / name, quality=quality, method=6)
    print(name, im.size, (out / name).stat().st_size // 1024, "KB")


def relief(zoom, lat, lon, reach):
    """The elevation round a place, in meters above the sea, with the meters a sample of it is across."""
    n = 2 ** zoom
    cx = (lon + 180) / 360 * n
    cy = (1 - math.asinh(math.tan(math.radians(lat))) / math.pi) / 2 * n
    x0, y0, span = int(cx) - reach, int(cy) - reach, 2 * reach + 1
    dem = np.zeros((span * 256, span * 256), np.float32)
    for j in range(span):
        for i in range(span):
            url = f"https://s3.amazonaws.com/elevation-tiles-prod/terrarium/{zoom}/{x0 + i}/{y0 + j}.png"
            t = np.asarray(Image.open(fetch(url, f"dem/{zoom}-{x0 + i}-{y0 + j}.png")).convert("RGB"), dtype=np.float32)
            dem[j * 256:(j + 1) * 256, i * 256:(i + 1) * 256] = t[..., 0] * 256 + t[..., 1] + t[..., 2] / 256 - 32768
    up = 3
    dem = np.asarray(Image.fromarray(dem).resize((dem.shape[1] * up, dem.shape[0] * up), Image.BICUBIC)).copy()
    return dem, 40075016.7 * math.cos(math.radians(lat)) / n / 256 / up


def panorama(dem, colour, px, ex, ey, eye, view, rows, top, haze_c, haze_m, soft=False):
    """The view all round from a place over the relief, from top degrees above the horizon to 0.6 below it."""
    cols = 8192
    far = np.geomspace(1500 if soft else 200, 29000, 5200).astype(np.float32)  # soft: nothing near, to tower over it all
    bearing = np.radians((np.arange(cols) + .5) / cols * 360 + view)
    image = np.zeros((rows, cols, 4), np.float32)
    want = np.linspace(top, -.6, rows)
    for k in range(0, cols, 512):
        b = bearing[k:k + 512, None]
        sx = np.clip((ex + np.sin(b) * far / px).astype(int), 0, dem.shape[1] - 1)
        sy = np.clip((ey - np.cos(b) * far / px).astype(int), 0, dem.shape[0] - 1)
        high = dem[sy, sx]
        if soft:  # the outline too is read between the samples
            gx = np.clip(ex + np.sin(b) * far / px, 0, dem.shape[1] - 1.001)
            gy = np.clip(ey - np.cos(b) * far / px, 0, dem.shape[0] - 1.001)
            ix, iy = gx.astype(int), gy.astype(int)
            fx, fy = gx - ix, gy - iy
            high = ((dem[iy, ix] * (1 - fx) + dem[iy, ix + 1] * fx) * (1 - fy)
                    + (dem[iy + 1, ix] * (1 - fx) + dem[iy + 1, ix + 1] * fx) * fy)
        rise = np.degrees(np.arctan2(high - eye - far ** 2 / 1.5e7, far))
        horizon = np.maximum.accumulate(rise, axis=1)
        for i in range(sx.shape[0]):
            at = np.searchsorted(horizon[i], want)
            ok = at < far.size
            s = at[ok]
            if soft:  # the distance found between two samples, or near cliffs come out as stairs
                a = np.maximum(s - 1, 0)
                step = horizon[i, s] - horizon[i, a]
                part = np.where(step > 0, (want[ok] - horizon[i, a]) / np.maximum(step, 1e-6), 1)
                dist = far[a] + (far[s] - far[a]) * np.clip(part, 0, 1)
                gx = np.clip(ex + np.sin(bearing[k + i]) * dist / px, 0, dem.shape[1] - 1.001)
                gy = np.clip(ey - np.cos(bearing[k + i]) * dist / px, 0, dem.shape[0] - 1.001)
                ix, iy = gx.astype(int), gy.astype(int)
                fx, fy = (gx - ix)[:, None], (gy - iy)[:, None]
                seen = (colour[iy, ix] * (1 - fx) * (1 - fy) + colour[iy, ix + 1] * fx * (1 - fy)
                        + colour[iy + 1, ix] * (1 - fx) * fy + colour[iy + 1, ix + 1] * fx * fy)
            else:
                seen = colour[sy[i, s], sx[i, s]]
            haze = (1 - np.exp(-far[s] / haze_m))[:, None]
            image[ok, k + i, :3] = seen * (1 - haze) + haze_c * haze
            image[ok, k + i, 3] = 1
    image[..., :3] = np.clip(image[..., :3], 0, 1) ** (1 / 2.2)
    print("highest at", want[image[..., 3].max(axis=1).argmax()], "degrees")
    return Image.fromarray((image * 255).astype(np.uint8), "RGBA")


def sky():
    im = Image.open(haven("wasteland_clouds_puresky", "tonemapped")).convert("RGB").resize((4096, 2048), Image.LANCZOS)
    a = np.asarray(im)
    light = np.asarray(im.convert("L").filter(ImageFilter.GaussianBlur(12)), dtype=float)[:1024]
    row, col = np.unravel_index(light.argmax(), light.shape)
    print("sun found at height", 90 - row * 180 / 2048)
    a = np.roll(a, round(SUN[0] / 360 * 4096) - col, axis=1)
    save(Image.fromarray(a[:1024 + 32]), "sky.webp", 88)


def ground():
    for asset, name, px in [("grass_path_3", "path", 1024), ("forrest_ground_01", "grass", 1024),
                            ("forest_leaves_04", "forest", 1024), ("ganges_river_pebbles", "shore", 1024),
                            ("mossy_rock", "rock", 1024), ("pine_bark", "bark", 512)]:
        files = json.loads(fetch(f"https://api.polyhaven.com/files/{asset}", f"{asset}.json").read_text())
        diffuse = next(k for k in files if k.lower() in ("diffuse", "diff", "albedo"))
        for key, kind, quality in [(diffuse, "", 82), ("nor_gl", "_n", 80)]:
            im = Image.open(haven(asset, key, "1k", "jpg")).convert("RGB").resize((px, px), Image.LANCZOS)
            save(im, f"{name}{kind}.webp", quality)


# Where each twig stands in the fir model's texture, as shares of its side: its box, and its foot.
TWIGS = [((.185, .04, .435, .315), (.306, .309)), ((.65, .035, .94, .372), (.808, .366)),
         ((.30, .397, .65, .778), (.483, .773)), ((.63, .45, .962, .833), (.79, .827))]


def bleed(im):
    """Fills what is see-through with the colour around it, so that shrunk copies get no dark rims."""
    a = np.asarray(im, dtype=np.float32) / 255
    rgb, alpha = a[..., :3], a[..., 3:]
    out = rgb * (alpha > .5)
    seen = (alpha > .5).astype(np.float32)
    for r in (2, 8, 32, 128):
        def blur(x):
            return np.asarray(Image.fromarray((np.clip(x, 0, 1) * 255).astype(np.uint8)).filter(ImageFilter.GaussianBlur(r)), dtype=np.float32) / 255
        c, s = blur(out), blur(seen[..., 0])[..., None]
        out = np.where(seen > 0, out, np.where(s > .02, c / np.maximum(s, .02), 0))
        seen = np.maximum(seen, s > .02)
    return Image.fromarray((np.clip(np.concatenate([out, alpha], -1), 0, 1) * 255).astype(np.uint8), "RGBA")


def paste(canvas, twig, foot, at, angle, scale, shade):
    """Pastes twig with its foot at a point, growing at angle degrees clockwise from up."""
    w, h = max(2, round(twig.width * scale)), max(2, round(twig.height * scale))
    side = 2 * int(math.hypot(w, h)) + 4
    box = Image.new("RGBA", (side, side))
    im = twig.resize((w, h), Image.LANCZOS)
    r, g, b, a = im.split()
    im = Image.merge("RGBA", [c.point(lambda v: min(255, int(v * shade))) for c in (r, g, b)] + [a])
    box.paste(im, (side // 2 - round(foot[0] * w), side // 2 - round(foot[1] * h)))
    box = box.rotate(-angle, Image.BICUBIC)
    canvas.alpha_composite(box, (max(0, round(at[0] - side / 2)), max(0, round(at[1] - side / 2)))) \
        if at[0] >= side / 2 and at[1] >= side / 2 else canvas.alpha_composite(
            box.crop((max(0, round(side / 2 - at[0])), max(0, round(side / 2 - at[1])), side, side)),
            (max(0, round(at[0] - side / 2)), max(0, round(at[1] - side / 2))))


def boughs():
    """Whole boughs, seen from above, put together from the twigs of the fir model: four side by side, tips up."""
    diff = Image.open(haven("fir_sapling_medium", "twigs_diff", "2k", "png")).convert("RGB")
    alpha = Image.open(haven("fir_sapling_medium", "twigs_alpha", "2k", "png")).convert("L")
    sheet = diff.copy()
    alpha.paste(0, (round(.86 * alpha.width), round(.74 * alpha.height), alpha.width, alpha.height))  # a bare stick
    sheet.putalpha(alpha)
    n = sheet.width
    twigs = []
    for (x0, y0, x1, y1), (fx, fy) in TWIGS:
        cut = sheet.crop((round(x0 * n), round(y0 * n), round(x1 * n), round(y1 * n)))
        twigs.append((cut, ((fx - x0) / (x1 - x0), (fy - y0) / (y1 - y0))))
    atlas = Image.new("RGBA", (2048, 1024))
    for k in range(4):
        c = Image.new("RGBA", (1024, 2048))
        todo = []
        lean = rng.uniform(-3, 3)
        for t in np.linspace(.04, .93, 17):  # up the stem
            x, y = 512 + 60 * math.sin(t * 2.4 + k) * t, 2030 - 1720 * t
            reach = 520 * min(1, .4 + 2.2 * t) * (1 - t) ** .75 * rng.uniform(.75, 1.05)
            for side in (-1, 1):
                a = side * rng.uniform(42, 60) + lean
                for s in np.arange(reach * .95, 20, -88):  # in from the tip of the side branch
                    px = x + math.sin(math.radians(a)) * s
                    py = y - math.cos(math.radians(a)) * s
                    todo.append((s, px, py, a + rng.uniform(-22, 22), rng.uniform(.38, .5)))
            todo.append((300 * t, x, y, rng.uniform(-14, 14), .5))
        todo.sort(key=lambda p: -p[0] + rng.uniform(-90, 90))
        for s, px, py, a, scale in todo:
            twig, foot = twigs[rng.integers(4)]
            paste(c, twig, foot, (px, py), a, scale, .72 + .5 * min(1, s / 420) + rng.uniform(-.08, .08))
        atlas.paste(c.resize((512, 1024), Image.LANCZOS), (512 * k, 0))
    save(bleed(atlas), "boughs.webp", 84)


def leaves():
    """A spray of birch leaves, from the leaves the Generated world's trees already use."""
    leaf = Image.open(OUT.parent / "plants/leaves.webp").convert("RGBA")
    c = Image.new("RGBA", (1024, 1024))
    for r in sorted(rng.uniform(0, 1, 190) ** .55, reverse=True):
        a = rng.uniform(0, 2 * math.pi)
        at = (512 + 430 * r * math.cos(a), 512 + 430 * r * math.sin(a))
        paste(c, leaf, (.5, .5), at, rng.uniform(0, 360), rng.uniform(.26, .42), rng.uniform(.6, 1.2))
    save(bleed(c.resize((512, 512), Image.LANCZOS)), "leaves.webp", 84)


def noise(shape, cell, octaves=5):
    """Smooth noise around 0, cells of cell samples and finer."""
    out, amp = np.zeros(shape, np.float32), 1.0
    for _ in range(octaves):
        small = rng.uniform(-1, 1, (max(2, int(shape[0] / cell) + 2), max(2, int(shape[1] / cell) + 2))).astype(np.float32)
        out += amp * np.asarray(Image.fromarray(small).resize((shape[1], shape[0]), Image.BICUBIC))
        cell, amp = max(1, cell / 2), amp / 2
    return out


def mountains():
    zoom, lat, lon, reach = 12, 48.691, -113.525, 5  # over Saint Mary Lake
    dem, px = relief(zoom, lat, lon, reach)
    up = 3
    lake = 1367.0  # Saint Mary Lake, meters above the sea
    # the viewer is on the water, as far from any shore as the lake allows
    water = Image.fromarray((np.abs(dem[::up, ::up] - lake) < 4).astype(np.uint8) * 255)
    open_water = np.asarray(water.filter(ImageFilter.BoxBlur(40)), dtype=float)
    iy, ix = np.unravel_index(open_water.argmax(), open_water.shape)
    ex, ey = float(ix * up), float(iy * up)
    print("viewer at sample", ix, iy, "of the relief")
    gy, gx = np.gradient(dem, px)
    steep = np.hypot(gx, gy)
    # crags finer than the data shows, on the steep parts
    dem += np.clip(steep - .25, 0, 1.2) * (34 * (1 - 2 * np.abs(noise(dem.shape, 36, 5)))) + 5 * noise(dem.shape, 5, 2)
    gy, gx = np.gradient(dem, px)
    size = np.sqrt(1 + gx * gx + gy * gy)
    view = 317.0  # the azimuth that is straight ahead on the trail; the sun is over the open end of the valley
    az, high = math.radians(SUN[0] + view), math.radians(SUN[1] + 6)
    sun = (math.sin(az) * math.cos(high), -math.cos(az) * math.cos(high), math.sin(high))
    lit = np.clip((-gx * sun[0] - gy * sun[1] + sun[2]) / size, 0, 1)
    rough, fine = noise(dem.shape, 60, 6), noise(dem.shape, 4, 2)
    slope = np.hypot(gx, gy)
    h = dem - lake
    rock = np.array([.36, .32, .29]) * (1 + .22 * np.sin(h / 23 + rough * 2.5) + .2 * fine)[..., None]
    wood = np.array([.055, .085, .045]) * (1 + .75 * fine)[..., None]
    meadow = np.array([.17, .18, .08]) * (1 + .3 * fine)[..., None]
    snow = np.array([.86, .89, .95])
    ramp = lambda x, a, b: np.clip((x - a) / (b - a), 0, 1)[..., None]
    c = rock + (meadow - rock) * ramp(slope + .25 * rough, .85, .55)
    c = c + (wood - c) * (1 - ramp(h + 170 * rough, 560, 700)) * ramp(slope + .2 * rough, 1.25, .95)
    c = c + (snow - c) * ramp(h + 200 * rough, 760, 980) * ramp(slope + .3 * fine, .95, .7)
    c = c * (lit[..., None] * np.array([2.9, 2.1, 1.35]) + np.array([.26, .34, .48]))

    rows = 720
    im = panorama(dem, c, px, ex, ey, lake + 40, view, rows, 21.0, np.array([.80, .80, .80]), 21000)
    save(bleed(im).resize((8192, rows)), "mountains.webp", 82)


CANYON = OUT.parent / "canyon"
CANYON_SUN = (75.0, 20.9)  # web/static/canyon.js knows it


def canyon_sky():
    im = Image.open(haven("qwantani_late_afternoon_puresky", "tonemapped")).convert("RGB").resize((4096, 2048), Image.LANCZOS)
    a = np.asarray(im)
    light = np.asarray(im.convert("L").filter(ImageFilter.GaussianBlur(12)), dtype=float)[:1024]
    row, col = np.unravel_index(light.argmax(), light.shape)
    print("sun found at height", 90 - row * 180 / 2048)
    a = np.roll(a, round(CANYON_SUN[0] / 360 * 4096) - col, axis=1)
    save(Image.fromarray(a[:1024 + 32]), "sky.webp", 86, CANYON)


def canyon_ground():
    for asset, name in [("cliff_side", "rock"), ("red_sand", "sand")]:
        files = json.loads(fetch(f"https://api.polyhaven.com/files/{asset}", f"{asset}.json").read_text())
        diffuse = next(k for k in files if k.lower() in ("diffuse", "diff", "albedo"))
        for key, kind, quality in [(diffuse, "", 80), ("nor_gl", "_n", 76)]:
            im = Image.open(haven(asset, key, "1k", "jpg")).convert("RGB")
            save(im, f"{name}{kind}.webp", quality, CANYON)


def canyon_mesas():
    """The far mesas, drawn from the elevation of Monument Valley."""
    dem, px = relief(12, 36.985, -110.11, 5)
    half = dem.shape[0] // 2
    ex, ey = half, half
    eye = float(dem[ey, ex]) + 90  # over the plain, so that no mesa near by towers out of the picture
    gy, gx = np.gradient(dem, px)
    size = np.sqrt(1 + gx * gx + gy * gy)
    az, high = math.radians(CANYON_SUN[0]), math.radians(CANYON_SUN[1])
    sun = (math.sin(az) * math.cos(high), -math.cos(az) * math.cos(high), math.sin(high))
    lit = np.clip((-gx * sun[0] - gy * sun[1] + sun[2]) / size, 0, 1)
    slope = np.hypot(gx, gy)
    h = dem - eye
    ramp = lambda x, a, b: np.clip((x - a) / (b - a), 0, 1)[..., None]
    band = 1 + .18 * np.sin(h / 9 + noise(dem.shape, 60, 4) * 2) + .12 * noise(dem.shape, 4, 2)
    rock = np.array([.40, .13, .06]) * band[..., None]
    sand = np.array([.42, .22, .11]) * (1 + .15 * noise(dem.shape, 30, 4))[..., None]
    c = sand + (rock - sand) * ramp(slope, .25, .6)
    c = c * (lit[..., None] * np.array([2.3, 1.7, 1.15]) + np.array([.28, .28, .38]))
    im = panorama(dem, c, px, ex, ey, eye, 0, 500, 16.0, np.array([.72, .50, .42]), 30000, soft=True)
    save(bleed(im).resize((4096, 500), Image.LANCZOS), "mesas.webp", 82, CANYON)


for job in sys.argv[2:] or ["sky", "ground", "boughs", "leaves", "mountains"]:
    globals()[job]()
