# Dispatch pitch (internal)

`dispatch.html` is a single self-contained page (screenshots and icons embedded).
Open it in any browser, or email it.

Screenshots are the real app UI served with made-up data for a fictional
company (Northwind Labs), never real mail or sessions: `tools/demo-shots.cjs`
answers every `/api/v1` call from `tools/demo-fixture.cjs` and blocks the
live socket, so nothing from the running server reaches the page.

Regenerate:

    node docs/pitch/tools/demo-shots.cjs http://127.0.0.1:<port> ~/.jcode/scratch/pitch
    (cd ~/.jcode/scratch/pitch && for n in *.png; do magick $n -resize 1800x -quality 82 ${n%.png}.webp; done)
    (cd ~/.jcode/scratch/pitch && python3 ~/Data/Projects/jcode-manager/docs/pitch/tools/build.py)

(The Playwright script expects the cached chromium headless shell; see ~/.jcode/scratch/pw.)
