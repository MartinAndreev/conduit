"""Writes the Finder layout (DS_Store) of the macOS disk image.

Usage: layout.py <mounted image> <output file>

Needs `pip install ds-store mac-alias`. Run it only when the layout changes: see README.md.
"""

import os
import sys

from ds_store import DSStore
from mac_alias import Alias

WIDTH, HEIGHT = 660, 420
TITLE_BAR = 28

volume, output = sys.argv[1:]
background = os.path.join(volume, ".background", "background.tiff")

# Every release is a new volume, so only the volume name and the path in the alias still match. A
# bookmark (pBBk) looks for the volume by its id and can't be used here.
alias = Alias.for_file(background)
alias.volume.posix_path = f"/Volumes/{os.fsdecode(alias.volume.name)}"

if os.path.exists(output):
    os.remove(output)

with DSStore.open(output, "w+") as store:
    store["."]["vSrn"] = ("long", 1)
    store["."]["bwsp"] = {
        "WindowBounds": f"{{{{240, 240}}, {{{WIDTH}, {HEIGHT + TITLE_BAR}}}}}",
        "ShowStatusBar": False,
        "ShowToolbar": False,
        "ShowTabView": False,
        "ShowPathbar": False,
        "ShowSidebar": False,
        "ContainerShowSidebar": False,
        "PreviewPaneVisibility": False,
    }
    store["."]["icvl"] = ("type", "icnv")
    store["."]["icvp"] = {
        "viewOptionsVersion": 1,
        "arrangeBy": "none",
        "gridOffsetX": 0.0,
        "gridOffsetY": 0.0,
        "gridSpacing": 100.0,
        "iconSize": 128.0,
        "textSize": 14.0,
        "labelOnBottom": True,
        "showIconPreview": True,
        "showItemInfo": False,
        "scrollPositionX": 0.0,
        "scrollPositionY": 0.0,
        "backgroundType": 2,
        "backgroundColorRed": 1.0,
        "backgroundColorGreen": 1.0,
        "backgroundColorBlue": 1.0,
        "backgroundImageAlias": alias.to_bytes(),
    }
    # An image has one of these two.
    store["Conduit.app"]["Iloc"] = (180, 205)
    store["Conduit Dev.app"]["Iloc"] = (180, 205)
    store["Applications"]["Iloc"] = (480, 205)
    # Kept out of sight for people who show hidden files.
    store[".background"]["Iloc"] = (180, 800)
