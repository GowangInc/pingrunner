#!/usr/bin/env python3
"""Build one offline document with no external origins, file access or server."""
import base64
import hashlib
import sys
from pathlib import Path

ui = Path(__file__).resolve().parents[1] / 'ui'
planner, runtime, dest = map(Path,sys.argv[1:])


def encode(data):
    return base64.b64encode(data).decode('ascii')


def digest(text):
    return encode(hashlib.sha256(text.encode('utf8')).digest())


source = (ui/'index.html').read_text()
style = (ui/'pingrunner.css').read_text().replace('ICONS_DATA',encode((ui/'icons.png').read_bytes()))
script = runtime.read_text() + '\n' + (ui/'app.js').read_text().replace('PLANNER_DATA',encode(planner.read_bytes()))
assert '</script' not in script.lower()
for marker, value in {'SCRIPT_HASH':digest(script), 'STYLE_HASH':digest(style), 'ICON_DATA':encode((ui/'icon.png').read_bytes()), 'BANNER_DATA':encode((ui/'banner.png').read_bytes()), 'STYLE_DATA':style, 'SCRIPT_DATA':script}.items():
    assert source.count(marker) == 1, marker
    source = source.replace(marker,value)
dest.parent.mkdir(exist_ok=True,parents=True)
dest.write_text(source)
