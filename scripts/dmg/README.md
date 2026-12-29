# The macOS disk image window

`scripts/package-macos-app.sh --dmg` copies two files from here into the image:

| File | What it is |
|---|---|
| `background.tiff` | The background, 660 × 420 points, in normal and Retina size. Made from `background.svg`. |
| `DS_Store` | The Finder layout: window size, icon size and places, and which file is the background. Made by `layout.py`. |

A release build only copies them, so it needs no extra tools and doesn't start Finder.

The violet `#8555ee` is there for a reason. Finder writes the icon names in black or white depending on the system
appearance, and both have a contrast of at least 4.5:1 on it. Keep the darker arcs away from the names.

## Changing the background

1. Edit `background.svg`. The font is Funnel Display, the one from the website.
2. Export it as PNG at 660 × 420 (`bg.png`) and at 1320 × 840 (`bg@2x.png`).
3. Join them: `sips -s dpiWidth 144 -s dpiHeight 144 bg@2x.png && tiffutil -cathidpicheck bg.png bg@2x.png -out background.tiff`

## Changing the layout

Change the numbers in `layout.py`, then run it against any image that already has the background:

```bash
python3 -m venv /tmp/dmg-venv && /tmp/dmg-venv/bin/pip install ds-store==1.3.4 mac-alias==2.2.4
./scripts/package-macos-app.sh --dmg
hdiutil attach -nobrowse -noautoopen bin/Conduit-0.0.0-dev-darwin-arm64.dmg   # prints where it is mounted
/tmp/dmg-venv/bin/python scripts/dmg/layout.py /Volumes/Conduit scripts/dmg/DS_Store
hdiutil detach /Volumes/Conduit
```

The image must be called `Conduit`: the layout finds its background by that name.
