#!/usr/bin/env python3
"""Local guardrail, not a substitute for inspecting the outgoing source list."""
import base64
import io
import re
import stat
import subprocess
import sys
import tarfile
import zipfile
from pathlib import Path, PurePosixPath

ROOT = Path(__file__).resolve().parents[1]
ALLOWED = frozenset((ROOT / 'tools/public-files.txt').read_text().splitlines())
LIMIT = 256 * 1024 * 1024
# Keep diagnostics value-free: even a file name can disclose a profile or account.
PRIVATE = re.compile(rb'''(?ix)
    -----BEGIN\s+(?:[A-Z0-9]+\s+)*PRIVATE\s+KEY-----
    |(?:https?|ss|trojan|anytls|vmess|vless)://[^\x00-\x20\x7f<>"']*(?:@|[?&](?:token|auth|key|secret|sub|access_token)=|/sub(?:scribe|scription)?/[^\s]{10,})
    |(?:trojan|vmess|vless|ss|anytls)://[\w+/=-]{8,}
    |(?:^|[\r\n,{\s])['"]?(?:password|passwd|api[_-]?key|client[_-]?secret|access[_-]?token|refresh[_-]?token|auth[_-]?key|secret)['"]?\s*[:=]\s*['"]?[a-z0-9_+/.=-]{8,}
    |(?:ghp_|github_pat_|tskey-|sk-(?:proj-)?|AKIA)[a-zA-Z0-9_-]{16,}
    |(?:/home/|/Users/)[\w.-]+/|(?<![\w.-])[\w.-]+\.[\w-]+\.ts\.net\b
    |(?<![\d.])(?:10\.\d{1,3}|192\.168|172\.(?:1[6-9]|2\d|3[01])|100\.(?:6[4-9]|[7-9]\d|1[01]\d|12[0-7]))\.\d{1,3}\.\d{1,3}(?![\d./])
    |fd7a:115c:a1e0:[0-9a-f:]+(?![\da-f:/])
    |PINGRUNNER_PRIVATE_SENTINEL_[A-Z0-9]{8,}
''')


def require(ok, reason):
    if not ok:
        raise ValueError(reason)


# Go packs unrelated literals back to back, without terminators. Recognize
# only public protocol names and reviewed adjacent library literals in Go
# executables. Never exempt a binary, an arbitrary token or a whole line.
GO_LITERALS = re.compile(rb'''(?x)
    sk-(?:ecdsa-sha2-nistp256|ssh-ed25519)(?:-cert-v01)?@openssh\.com
    |apply-disk-config|tskey-client- tailscale-cli
    |decoding\ wrapped\ auth-key:\ signature(?:\ decode)?:\ %v
    |\.mullvad\.ts\.net\.|fd7a:115c:a1e0: :53(?![0-9a-fA-F:])
    |geoip6/users/
    |splice\ read,\ password[=] postquantum
    |hijack\ conn,\ password[=] aes-128-gcmaes-192-gcmaes-256-gcm
''')
# A DEX string terminator followed by the next string's length is not a
# UTF-16 character. Decode only actual runs of interleaved ASCII and NUL.
WIDE = re.compile(rb'(?:[\t\r\n -~]\x00){7,}[\t\r\n -~]?')


def scan(data, *, executable=False):
    require(len(data) <= LIMIT, 'size limit')
    if executable and not data.startswith(b'dex\n') and b'\xff Go buildinf:' in data:
        data = GO_LITERALS.sub(b'\0', data)
    require(not PRIVATE.search(data), 'sensitive content')
    if executable:
        for text in WIDE.finditer(data):
            require(not PRIVATE.search(text[0].replace(b'\0', b'')), 'sensitive content')
    elif b'\0' in data:
        require(not PRIVATE.search(data.replace(b'\0', b'')), 'sensitive content')


# Scan embedded programs and images as bytes. Base64 runs in real Wasm can
# contain hundreds of apparent key prefixes that are not in the program.
EMBEDDED = re.compile(rb"""atob\(['"]([A-Za-z0-9+/=]+)['"]\)|data:image/png;base64,([A-Za-z0-9+/=]+)(?=['")\s]|$)""")


def inspect_embed(match):
    payload = base64.b64decode(match[1] or match[2], validate=True)
    scan(payload)
    if payload.startswith(b'\0asm\x01\0\0\0' if match[1] else b'\x89PNG\r\n\x1a\n'):
        return b''
    return match[0]


def source(name, data):
    require(name in ALLOWED, 'unapproved source path')
    if name.startswith('ui/') and name.endswith('.png'):
        require(data.startswith(b'\x89PNG\r\n\x1a\n') and data.endswith(b'IEND\xaeB`\x82'), 'invalid art')
        require(not any(x in data for x in (b'tEXt', b'zTXt', b'iTXt', b'eXIf')), 'embedded art metadata')
    else:
        require(b'\0' not in data, 'unexpected binary')
        data.decode('utf8')
    scan(data)


def archive(name, data, depth=0, budget=None):
    if budget is None:
        budget = [LIMIT * 2, 4096]
    budget[0] -= len(data)
    budget[1] -= 1
    require(depth <= 6 and min(budget) >= 0, 'archive limits')
    p = PurePosixPath(name)
    require(not p.is_absolute() and '..' not in p.parts and '\\' not in name, 'unsafe member')
    require(p.name not in {'.env', 'profiles.yaml', 'config.json', 'state.db'} and p.suffix.lower() not in {'.log','.key','.p12','.pem','.jks','.keystore','.pcap','.sqlite','.har'}, 'private member')
    scan(name.encode())
    stream = io.BytesIO(data)
    if zipfile.is_zipfile(stream):
        with zipfile.ZipFile(stream) as package:
            names = set()
            for info in package.infolist():
                require(info.filename not in names and not stat.S_ISLNK(info.external_attr >> 16), 'duplicate or linked member')
                names.add(info.filename)
                require(info.file_size <= min(LIMIT, budget[0]), 'expanded size')
                archive(info.filename, package.read(info), depth + 1, budget)
    elif name.endswith(('.tar', '.tar.gz', '.tgz')) or data.startswith(b'\x1f\x8b'):
        stream.seek(0)
        with tarfile.open(fileobj=stream, mode='r:*') as package:
            for info in package:
                require((info.isdir() or info.isreg()) and info.size <= min(LIMIT,budget[0]), 'unsafe tar member')
                archive(info.name, package.extractfile(info).read() if info.isreg() else b'', depth + 1, budget)
    else:
        require(not name.endswith(('.apk', '.zip', '.aar', '.jar')), 'unreadable archive')
        if p.suffix.lower() == '.html':
            data = EMBEDDED.sub(inspect_embed, data)
        scan(data, executable=data.startswith((b'\x7fELF', b'\xca\xfe\xba\xbe', b'\xcf\xfa\xed\xfe', b'dex\n')))


def git(*args, input=None):
    return subprocess.check_output(['git', *args], input=input, stderr=subprocess.DEVNULL)


def tree(rev=None, seen=None):
    listing = git('ls-tree','-rz',rev) if rev else git('ls-files','-sz')
    for record in listing.split(b'\0'):
        if not record:
            continue
        meta, path = record.split(b'\t', 1)
        mode, field, last = meta.split()
        require(mode in (b'100644', b'100755'), 'symbolic link or submodule')
        require(rev is not None or last == b'0', 'unmerged index')
        oid = last if rev else field
        key = path, oid
        if seen is not None:
            if key in seen:
                continue
            seen.add(key)
        source(path.decode(), git('cat-file','blob',oid))


def history(heads):
    seen = set()
    for head in heads:
        require(re.fullmatch(rb'[a-f0-9]{40}|[a-f0-9]{64}', head), 'invalid reference')
        require(git('cat-file','-t',head).strip() in (b'tag',b'commit'), 'unsupported reference')
        scan(git('cat-file','-p',head))
    if heads:
        for rev in git('rev-list','--stdin',input=b'\n'.join(heads)+b'\n').splitlines():
            scan(git('cat-file','commit',rev))
            tree(rev, seen)


def main(mode, *paths):
    if mode == 'staged':
        tree()
    elif mode == 'push':
        heads = []
        for row in sys.stdin.buffer:
            local, oid, remote, _ = row.split()
            scan(local + b' ' + remote)
            if oid.strip(b'0'):
                heads.append(oid)
        history(heads)
    elif mode == 'history':
        history(git('for-each-ref','--format=%(objectname)').splitlines())
    elif mode == 'source':
        for file in ROOT.rglob('*'):
            rel = file.relative_to(ROOT)
            if rel.parts[0] == '.git':
                continue
            require(not file.is_symlink(), 'linked source file')
            if file.is_file():
                source(rel.as_posix(), file.read_bytes())
    elif mode == 'package' and paths:
        for item in paths:
            file = Path(item)
            require(not file.is_symlink() and file.stat().st_size <= LIMIT, 'invalid package')
            archive(file.name, file.read_bytes())
    else:
        raise ValueError('expected source, staged, push, history or package FILE…')
    print('Public data check passed:', mode)


if __name__ == '__main__':
    try:
        main(*sys.argv[1:])
    except (ValueError, IndexError, OSError, RuntimeError, subprocess.CalledProcessError, tarfile.TarError, zipfile.BadZipFile, TypeError) as exc:
        print('Public data check refused:', str(exc) if type(exc) is ValueError else type(exc).__name__, file=sys.stderr)
        sys.exit(1)
