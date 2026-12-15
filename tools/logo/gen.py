#!/usr/bin/env python3
"""Draws the README logos with a number, in light and dark (CraftGO-Docs D82).

  python3 tools/logo/gen.py 5        -> "CDK 5" and "CraftGO Core Development Kit 5" (the default: major = CoreModule API)
  python3 tools/logo/gen.py 5.1      -> the same with "5.1" (digits and dots)

Two logos, each a folder here with light.svg.tmpl, dark.svg.tmpl, glyphs.json and config.json:
  short/ -> assets/CDK-logo.svg, assets/CDK-logo-dark.svg        ("CDK 5": badges, small places)
  full/  -> assets/CDK-logo-full.svg, assets/CDK-logo-full-dark.svg  (full name: the top of the README)
PNGs at 4x are written too when rsvg-convert is installed.
The mark and the words come from the templates, the digits from glyphs.json (the project owner's 0..9
logos). Glyphs are set by their outlines with a fixed gap, so 10 and 5.1 are spaced like the letters; the
dot is a square about as wide as the letters' stems, on the baseline. Standard library only, so CI can run it.
"""
import json, os, re, shutil, subprocess, sys

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.dirname(os.path.dirname(HERE))
VARIANTS = ("short", "full")


def number_svg(text, glyphs, fill, cfg):
    parts, right = [], None
    gap, dot = cfg["gap"], cfg["dot"]
    for ch in text:
        if ch == ".":
            x = right + gap
            parts.append(f'<rect x="{x:.2f}" y="{-dot:.2f}" width="{dot}" height="{dot}" rx="{dot / 7:.2f}" fill="{fill}"/>')
            right = x + dot
            continue
        g = glyphs[ch]
        dx = 0.0 if right is None else right + gap - g["minx"]   # the first digit keeps its own place
        tr = f' transform="translate({dx:.2f},0)"' if dx else ""
        parts.append(f'<path{tr} d="{g["d"]}" fill="{fill}"/>')
        right = g["maxx"] + dx
    width = max(cfg["min_width"], int(cfg["origin_x"] + right + cfg["margin"] + 0.999))
    return "".join(parts), width


def main():
    if len(sys.argv) != 2:
        sys.exit(__doc__)
    text = sys.argv[1].removeprefix("v")
    if not re.fullmatch(r"[0-9]+(\.[0-9]+)*", text):
        sys.exit(f"logo number must be digits and dots, got {text!r}")
    rsvg = shutil.which("rsvg-convert")
    for variant in VARIANTS:
        d = os.path.join(HERE, variant)
        cfg = json.load(open(os.path.join(d, "config.json")))
        data = json.load(open(os.path.join(d, "glyphs.json")))
        for theme, suffix in (("light", ""), ("dark", "-dark")):
            tmpl = open(os.path.join(d, f"{theme}.svg.tmpl")).read()
            number, width = number_svg(text, data["digits"], data["fill"][theme], cfg)
            svg = tmpl.replace("{{NUMBER}}", number).replace("{{WIDTH}}", str(width)).replace("{{LABEL}}", text)
            out = os.path.join(ROOT, "assets", cfg["out"] + suffix + ".svg")
            open(out, "w").write(svg)
            print("wrote", os.path.relpath(out, ROOT))
            if rsvg:
                subprocess.run([rsvg, "-z", "4", "-o", out[:-4] + ".png", out], check=True)
                print("wrote", os.path.relpath(out[:-4] + ".png", ROOT))
    if not rsvg:
        print("rsvg-convert not found: PNGs not updated (apt install librsvg2-bin / brew install librsvg)")
    open(os.path.join(HERE, "current"), "w").write(text + "\n")


if __name__ == "__main__":
    main()
