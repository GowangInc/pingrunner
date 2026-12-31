#!/usr/bin/env python3
"""Bind the native app or the separate WebAssembly demo into a local document."""
import base64
import hashlib
import sys
from pathlib import Path

ui = Path(__file__).resolve().parents[1] / 'ui'
dest = Path(sys.argv[-1])


def encode(data):
    return base64.b64encode(data).decode('ascii')


def digest(text):
    return encode(hashlib.sha256(text.encode('utf8')).digest())


source = (ui/'index.html').read_text()
style = (ui/'pingrunner.css').read_text().replace('ICONS_DATA',encode((ui/'icons.png').read_bytes()))
controls = (ui/'controls.js').read_text() + '\n'
if len(sys.argv) == 2:
    script = controls + (ui/'live.js').read_text()
    source = source.replace(" 'wasm-unsafe-eval'", '').replace('<button id="layout" data-act="layout" aria-label="Change preview device"></button>', '')
else:
    planner, runtime = map(Path, sys.argv[1:3])
    script = runtime.read_text() + '\n' + controls + (ui/'app.js').read_text().replace('PLANNER_DATA',encode(planner.read_bytes()))
    source = source.replace('<title>Pingrunner</title>', '<title>Pingrunner · Offline Demo</title>').replace('>ABOUT</button>', '>OFFLINE DEMO</button>').replace('aria-label="Network status"', 'aria-label="Simulated network status"').replace('Starting Pingrunner…', 'Starting the offline route planner…')
assert '</script' not in script.lower()
banner = 'icon.png' if len(sys.argv) == 2 else 'banner.png'
for marker, value in {'SCRIPT_HASH':digest(script), 'STYLE_HASH':digest(style), 'ICON_DATA':encode((ui/'icon.png').read_bytes()), 'BANNER_DATA':encode((ui/banner).read_bytes()), 'STYLE_DATA':style, 'SCRIPT_DATA':script}.items():
    assert source.count(marker) == 1, marker
    source = source.replace(marker,value)
dest.parent.mkdir(exist_ok=True,parents=True)
dest.write_text(source)
