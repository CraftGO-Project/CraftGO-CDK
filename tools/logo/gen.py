#!/usr/bin/env python3
"""Draws the README logo "CDK <number>" in light and dark (CraftGO-Docs D82).

  python3 tools/logo/gen.py 5        -> CDK 5   (the default: the major version = CoreModule API)
  python3 tools/logo/gen.py 5.1      -> CDK 5.1 (digits and dots)

Writes assets/CDK-logo.svg, assets/CDK-logo-dark.svg and, when rsvg-convert is installed, the PNGs at 4x.
The mark and "CDK" come from light.svg.tmpl / dark.svg.tmpl, the digits from glyphs.json (the project
owner's CDK0..CDK9 logos). Glyphs are set by their outlines with a fixed gap, so 10 and 5.1 are spaced
like the letters; the dot is a square as wide as the letters' stems, on the baseline.
Standard library only, so CI can run it.
"""
import json, os, re, shutil, subprocess, sys

HERE = os.path.dirname(os.path.abspath(__file__))
ROOT = os.path.dirname(os.path.dirname(HERE))
GAP = 6.5            # between glyph outlines, about the gap between C, D and K
DOT = 8.4            # dot size: the stem width of the letters, a little taller
MARGIN = 13          # right margin after the last glyph, as in the original logo
MIN_WIDTH = 372      # the one-digit logo's width
ORIGIN_X = 168.0     # the text group's translate x in the templates


def number_svg(text, glyphs, fill):
    if not re.fullmatch(r"[0-9]+(\.[0-9]+)*", text):
        sys.exit(f"logo number must be digits and dots, got {text!r}")
    parts, right = [], None
    for ch in text:
        if ch == ".":
            x = right + GAP
            parts.append(f'<rect x="{x:.2f}" y="{-DOT:.2f}" width="{DOT}" height="{DOT}" rx="1.2" fill="{fill}"/>')
            right = x + DOT
            continue
        g = glyphs[ch]
        dx = 0.0 if right is None else right + GAP - g["minx"]   # the first digit keeps its own place
        parts.append(f'<path transform="translate({dx:.2f},0)" d="{g["d"]}" fill="{fill}"/>' if dx else f'<path d="{g["d"]}" fill="{fill}"/>')
        right = g["maxx"] + dx
    width = max(MIN_WIDTH, int(ORIGIN_X + right + MARGIN + 0.999))
    return "".join(parts), width


def main():
    if len(sys.argv) != 2:
        sys.exit(__doc__)
    text = sys.argv[1].removeprefix("v")
    data = json.load(open(os.path.join(HERE, "glyphs.json")))
    rsvg = shutil.which("rsvg-convert")
    for theme, name in (("light", "CDK-logo"), ("dark", "CDK-logo-dark")):
        tmpl = open(os.path.join(HERE, f"{theme}.svg.tmpl")).read()
        number, width = number_svg(text, data["digits"], data["fill"][theme])
        svg = tmpl.replace("{{NUMBER}}", number).replace("{{WIDTH}}", str(width)).replace("{{LABEL}}", text)
        out = os.path.join(ROOT, "assets", name + ".svg")
        open(out, "w").write(svg)
        print("wrote", os.path.relpath(out, ROOT))
        if rsvg:
            png = out[:-4] + ".png"
            subprocess.run([rsvg, "-z", "4", "-o", png, out], check=True)
            print("wrote", os.path.relpath(png, ROOT))
        else:
            print("rsvg-convert not found: PNG not updated (apt install librsvg2-bin / brew install librsvg)")
    open(os.path.join(HERE, "current"), "w").write(text + "\n")


if __name__ == "__main__":
    main()
