#!/usr/bin/env python3
"""Package named inputs only. Never walk a live tree or include its Git history."""
import hashlib
import os
from pathlib import Path
import shutil
import subprocess
import sys
import zipfile

root = Path(__file__).resolve().parents[1]
mode, dest = sys.argv[1:]
out = Path(dest).resolve()
if out.is_relative_to(root):
    raise SystemExit('Use an output directory outside the source tree.')
out.mkdir(parents=True, exist_ok=True)


def check(*args):
    result = subprocess.run([sys.executable, '-B', root/'tools/check-public.py', *args])
    if result.returncode:
        raise SystemExit(result.returncode)


def bundle(target, files):
    with zipfile.ZipFile(target, 'w', compression=zipfile.ZIP_DEFLATED) as archive:
        for source, name in files:
            if source.is_symlink() or not source.is_file():
                raise SystemExit('Missing or linked package input.')
            archive.write(source, name)


if mode in ('linux', 'app-linux'):
    live = mode == 'app-linux'
    cache = Path(os.environ['CACHE']) if live else out
    directory = out/('Pingrunner-Linux-v3' if live else 'Pingrunner-Linux-v1')
    directory.mkdir(exist_ok=True)
    members = []
    files = [(root/'desktop/linux'/('live' if live else 'pingrunner'), 'pingrunner'), (root/'ui/icon.png', 'icon.png'),
             (cache/('Pingrunner.html' if live else 'Pingrunner-v1.html'), 'Pingrunner.html'), (root/'THIRD_PARTY_NOTICES.md', 'THIRD_PARTY_NOTICES.md')]
    if live:
        files.append((cache/'pingrunner-core', 'pingrunner-core'))
        files.append((root/'LICENSE', 'LICENSE'))
    for source, name in files:
        target = directory/name
        shutil.copyfile(source, target)
        target.chmod(0o755 if name in ('pingrunner','pingrunner-core') else 0o644)
        members.append((target, target.relative_to(out)))
    bundle(directory.with_suffix('.zip'), members)
elif mode == 'source':
    check('source')
    names = (root/'tools/public-files.txt').read_text().splitlines()
    bundle(out/'Pingrunner-source-v3.zip', [(root/name, Path('pingrunner')/name) for name in names])
elif mode == 'verify':
    packages = sorted(out.glob('Pingrunner-*.*'))
    allowed = {'Pingrunner-source-v3.zip', 'Pingrunner-Linux-v3.zip',
               'Pingrunner-macOS-v3.zip', 'Pingrunner-Android-v3.apk'}
    if any(path.name not in allowed for path in packages):
        raise SystemExit('Unexpected artifact. Keep test tools and local data outside the app directory.')
    if not packages:
        raise SystemExit('No artifacts found.')
    check('package', *packages)
    with (out/'SHA256SUMS').open('w') as sums:
        for path in packages:
            with path.open('rb') as stream:
                checksum = hashlib.file_digest(stream, 'sha256').hexdigest()
            print(checksum, ' ', path.name, sep='', file=sums)
else:
    raise SystemExit('Expected linux, source or verify.')
