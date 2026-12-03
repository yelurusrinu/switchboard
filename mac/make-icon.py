#!/usr/bin/env python3
"""Generates the Jcode Manager app icon: a dark rounded square with a terminal
caret and prompt line, in the app's accent colour. Kept as code so the icon is
reproducible and needs no binary asset in the repository."""
import sys
from PIL import Image, ImageDraw

SIZE = 1024
BG_TOP = (24, 26, 33)
BG_BOTTOM = (14, 15, 20)
ACCENT = (122, 162, 247)
MUTED = (86, 95, 122)


def main(out_path: str) -> None:
    # Vertical gradient background.
    base = Image.new("RGBA", (SIZE, SIZE), BG_BOTTOM)
    draw = ImageDraw.Draw(base)
    for y in range(SIZE):
        t = y / (SIZE - 1)
        draw.line(
            [(0, y), (SIZE, y)],
            fill=tuple(round(a + (b - a) * t) for a, b in zip(BG_TOP, BG_BOTTOM)),
        )

    # macOS-style squircle mask.
    mask = Image.new("L", (SIZE, SIZE), 0)
    ImageDraw.Draw(mask).rounded_rectangle(
        [0, 0, SIZE - 1, SIZE - 1], radius=round(SIZE * 0.225), fill=255
    )
    icon = Image.new("RGBA", (SIZE, SIZE), (0, 0, 0, 0))
    icon.paste(base, (0, 0), mask)

    art = ImageDraw.Draw(icon)
    stroke = round(SIZE * 0.058)

    # Chevron: the classic prompt caret.
    cx, cy = round(SIZE * 0.34), round(SIZE * 0.50)
    arm = round(SIZE * 0.15)
    art.line(
        [(cx - arm, cy - arm), (cx + round(arm * 0.75), cy), (cx - arm, cy + arm)],
        fill=ACCENT, width=stroke, joint="curve",
    )

    # Prompt line beside it.
    art.line(
        [(round(SIZE * 0.56), cy + arm), (round(SIZE * 0.78), cy + arm)],
        fill=MUTED, width=stroke,
    )

    # Three session dots: the "manage many agents" idea.
    r = round(SIZE * 0.028)
    for i, x in enumerate((0.60, 0.68, 0.76)):
        px, py = round(SIZE * x), round(SIZE * 0.31)
        colour = ACCENT if i == 0 else MUTED
        art.ellipse([px - r, py - r, px + r, py + r], fill=colour)

    icon.save(out_path)


if __name__ == "__main__":
    main(sys.argv[1] if len(sys.argv) > 1 else "icon-1024.png")
