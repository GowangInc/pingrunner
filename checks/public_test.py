#!/usr/bin/env python3
"""Use an isolated, fabricated Git history; never change the developer's index."""
import base64
import io
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import zipfile

GUARD = Path(__file__).resolve().parents[1] / 'tools/check-public.py'
MARKER = b'PINGRUNNER_' + b'PRIVATE_SENTINEL_' + b'EXAMPLE01'


def zip_of(name, payload):
    data = io.BytesIO()
    with zipfile.ZipFile(data, 'w', zipfile.ZIP_DEFLATED) as package:
        package.writestr(name, payload)
    return data.getvalue()


def exercise(directory):
    env = {k:v for k,v in os.environ.items() if not k.startswith('GIT_')}
    env.update(HOME=directory, GIT_CONFIG_NOSYSTEM='1')

    def run(*args, data=None):
        return subprocess.run(args, cwd=directory, input=data, capture_output=True, env=env)

    def git(*args, data=None):
        result = run('git', *args, data=data)
        result.check_returncode()
        return result.stdout.strip()

    def check(mode, expected, *args, data=None):
        result = run(sys.executable, GUARD, mode, *args, data=data)
        assert (result.returncode == 0) == expected, (mode, result.stderr)
        assert MARKER not in result.stdout + result.stderr

    git('init','-q','-b','main')
    for path, value, ok in [('README.md', b'example content', True), ('README.md', MARKER, False),
                            ('README.md', b'pass'+b'word: '+'fabricated_only'.encode(), False),
                            ('README.md', b'192.'+b'168.24.31', False), ('local.txt',b'example',False)]:
        oid = git('hash-object','-w','--stdin',data=value)
        git('update-index','--add','--cacheinfo','100644',oid,path)
        check('staged', ok)
    # A clean tip must not hide the first revision. fast-import only feeds this temporary repository.
    stream = b''
    for i, content in enumerate((MARKER, b'clean example'), 1):
        stream += (b'commit refs/heads/main\ncommitter Fixture <person@example.invalid> %d +0000\ndata 4\ntest\nM 100644 inline README.md\ndata %d\n' % (i,len(content))) + content + b'\n\n'
    git('fast-import','--quiet',data=stream)
    head = git('rev-parse','HEAD')
    check('history', False)
    check('push', False, data=b'refs/heads/main ' + head + b' refs/heads/main ' + b'0'*40 + b'\n')
    check('push', True, data=b'(delete) ' + b'0'*40 + b' refs/heads/main ' + head + b'\n')
    out = Path(directory)/'nested.zip'
    for name, value, ok in [('demo.html',b'example',True),('demo.html',MARKER,False),('demo.html',MARKER.decode().encode('utf-16le'),False),('../escape',b'example',False),('signer.jks', b'example', False)]:
        out.write_bytes(zip_of('phone.apk',zip_of(name, value)))
        check('package',ok,out)
    # Packed public identifiers must not mask a real finding in the same program.
    program = b'\x7fELF\xff Go buildinf:' + b'sk-' + b'ecdsa-sha2-nistp256' + b'@openssh.com'
    for content, ok in [(program, True), (program + MARKER, False),
                        (program + b'\0' + MARKER.decode().encode('utf-16be'), False),
                        (program + b', pass' + b'word=fabricated_only', False),
                        (program + b'fd7a:115c:a1e0:' + b':531', False),
                        (program + b'https://example.invalid/?' + b'token=fabricated_only', False),
                        (b'dex\n039\0\tPassword:\0\x0cPeerAPIName:\0', True)]:
        out.write_bytes(zip_of('phone.apk', zip_of('classes.dex', content)))
        check('package', ok, out)
    # The encoded program contains a key-like run; the decoded program is clean.
    wasm = b'\0asm\x01\0\0\0\0' + base64.b64decode(b'AK' + b'IA' + b'A'*16)
    for payload, suffix, ok in [(wasm, b'', True), (wasm + MARKER, b'', False),
                                (wasm, MARKER, False), (MARKER, b'', False)]:
        out.write_bytes(zip_of('demo.html', b"atob('" + base64.b64encode(payload) + b"')" + suffix))
        check('package', ok, out)
    for value, ok in [(b'BANNER_DATA', True), (base64.b64encode(b'\x89PNG\r\n\x1a\n' + MARKER), False)]:
        out.write_bytes(zip_of('demo.html', b'<img src="data:image/png;base64,' + value + b'">'))
        check('package', ok, out)
    out.write_bytes(zip_of('demo.html', b'AK' + b'IA' + b'A'*16))
    check('package', False, out)


if __name__ == '__main__':
    with tempfile.TemporaryDirectory() as directory:
        exercise(directory)
    print('Staged paths, outgoing history, private-data and nested package checks passed')
