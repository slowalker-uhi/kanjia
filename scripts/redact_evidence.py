# -*- coding: utf-8 -*-
"""Redaction helpers for audit evidence (Round 69, KJ-R69-005).

Every artifact that leaves the working tree (audit JSON, report snippets, ZIP
text entries, HAR/stderr dumps) goes through scrub_text / scrub / scrub_zip.
The rules keep the shape that makes the evidence useful (endpoint path, codec,
height, relative offsets, status, counts, timestamps) and replace the values
that identify a person, a host or a credential.

CLI:
  py -3 -X utf8 scripts/redact_evidence.py check  docs/audits/round-NN/x.json
  py -3 -X utf8 scripts/redact_evidence.py scrub  in.json [out.json]
  py -3 -X utf8 scripts/redact_evidence.py scrub  in.zip  out.zip
"""
import json
import os
import re
import sys
import zipfile

REDACTED = 'REDACTED'

# Query parameters that carry credentials. `t` is the media token in this
# project (api.js mediaURL appends the session token as ?t=).
SECRET_QUERY_KEYS = (
    't', 'token', 'access_token', 'auth', 'auth_token', 'key', 'api_key',
    'apikey', 'sig', 'signature', 'password', 'passwd', 'pwd', 'secret',
    'session', 'session_id', 'sid',
)
_QUERY_RE = re.compile(
    r"([?&;](?:" + "|".join(SECRET_QUERY_KEYS) + r")=)([^&\s\"'#<>]+)",
    re.IGNORECASE,
)
# A pure epoch-millisecond cursor is evidence (playback ?t=1798160872376), not
# a token; keep it readable.
_MS_RE = re.compile(r'^\d{10,13}$')

TEXT_SUFFIX = ('.json', '.jsonl', '.md', '.txt', '.log', '.har', '.csv', '.html',
               '.js', '.mjs', '.yaml', '.yml', '.xml', '.tsv')


def _auth(m):
    kind = m.group(2)
    return m.group(1) + ((kind + ' ') if kind else '') + REDACTED


# 16-hex identifiers: camera ids are scrubbed, while request ids (rid=...),
# truncated digests (sha256:...) and digest fields stay readable evidence.
_HEX_RE = re.compile(r'(?<![0-9a-f.])[0-9a-f]{16}(?![0-9a-f])')


def _hex_keep(s, start):
    pre = s[max(0, start - 16):start].lower()
    return (pre.endswith('sha256:') or 'rid' in pre[-8:] or 'request' in pre[-12:]
            or 'digest' in pre[-12:])


def _hex_sub(m):
    return m.group(0) if _hex_keep(m.string, m.start()) else 'camera-x'


def _query(m):
    key, val = m.group(1), m.group(2)
    if key.lower().endswith('t=') and _MS_RE.match(val):
        return key + val
    return key + REDACTED


_RULES = [
    # Authorization headers in headers, logs or JSON text.
    (re.compile(r'(?i)(authorization\s*[:=]\s*)(?:(bearer|basic|token)\s+)?[^\s"\',;}]+'), _auth),
    (re.compile(r'(?i)((?:set-)?cookie\s*[:=]\s*)[^\r\n"\']+'), r'\1' + REDACTED),
    # scheme://user:pass@host -> scheme://HOST@host (the host rule below runs next)
    (re.compile(r'((?:https?|rtsp|rtsps|ws|wss|rtmp)://)[^/\s@"\']+@'), r'\1HOST@'),
    (re.compile(r'((?:https?|rtsp|rtsps|ws|wss|rtmp)://)[^/\s"\'?#]+'), r'\1HOST'),
    (re.compile(r'\b(?:10\.\d{1,3}\.\d{1,3}\.\d{1,3}|192\.168\.\d{1,3}\.\d{1,3}'
               r'|172\.(?:1[6-9]|2\d|3[01])\.\d{1,3}\.\d{1,3})(?::\d+)?\b'), 'IP'),
    (re.compile(r'\b(?:[0-9a-fA-F]{2}:){5}[0-9a-fA-F]{2}\b'), 'MAC'),
    (re.compile(r'/vol\d+/[^\s"\'<>]*'), '/DATA/...'),
    (re.compile(r'/home/[^\s"\'<>]*'), '/HOME/...'),
    (re.compile(r'\b[0-9a-f]{12,16}#\d+\b'), 'lens-x'),
    (_HEX_RE, _hex_sub),
    (re.compile(r'(?i)\b(KANJIA_[A-Z0-9_]*(?:PASS|PASSWORD|TOKEN|SECRET|KEY)[A-Z0-9_]*=)[^\s"\']+'),
     r'\1' + REDACTED),
    (re.compile(r'(?i)\bssh' + r'pass\s+-p\s*\S+'), 'ssh' + 'pass -p ' + REDACTED),
    (re.compile(r'[\w.+-]+@[\w-]+\.[\w.-]+'), 'EMAIL'),
]

# What `check` looks for after scrubbing. Values are never printed.
_LEAK_RULES = [
    ('media-token', re.compile(r'[?&;]t=(?!REDACTED)[A-Za-z0-9_\-]{20,}')),
    ('query-secret', re.compile(r'(?i)[?&;](?:' + '|'.join(
        k for k in SECRET_QUERY_KEYS if k != 't') + r')=(?!REDACTED)[^&\s"\'#<>]{4,}')),
    ('private-ip', re.compile(r'\b(?:10\.\d{1,3}\.\d{1,3}\.\d{1,3}|192\.168\.\d{1,3}\.\d{1,3})')),
    ('lens-id', re.compile(r'\b[0-9a-f]{12,16}#\d+\b')),
    ('volume-path', re.compile(r'/vol\d+/')),
    ('bearer', re.compile(r'(?i)bearer\s+(?!REDACTED)\S+')),
    ('cookie', re.compile(r'(?i)cookie\s*[:=]\s*(?!REDACTED)\S+')),
    ('url-host', re.compile(r'(?:https?|rtsp|rtsps|ws|wss|rtmp)://(?!HOST)\S+')),
    ('sshpass', re.compile(r'(?i)sshpass\s+-p\s*(?!REDACTED)\S+')),
]


def scrub_text(text, secrets=None):
    if not isinstance(text, str) or not text:
        return text
    for s in (secrets or ()):
        if s and len(s) >= 4:
            text = text.replace(s, REDACTED)
    text = _QUERY_RE.sub(_query, text)
    for rx, rep in _RULES:
        text = rx.sub(rep, text)
    return text


def scrub(obj, secrets=None):
    if isinstance(obj, dict):
        out = {}
        for k, v in obj.items():
            nk = scrub_text(k, secrets) if isinstance(k, str) else k
            out[nk] = scrub(v, secrets)
        return out
    if isinstance(obj, list):
        return [scrub(v, secrets) for v in obj]
    if isinstance(obj, str):
        return scrub_text(obj, secrets)
    return obj


def leaks(text):
    """Return {kind: count} for anything the leak rules still find."""
    found = {}
    if not isinstance(text, str) or not text:
        return found
    for kind, rx in _LEAK_RULES:
        n = len(rx.findall(text))
        if n:
            found[kind] = n
    n = sum(1 for m in _HEX_RE.finditer(text) if not _hex_keep(text, m.start()))
    if n:
        found['hex-id'] = n
    return found


def scrub_json_bytes(data, secrets=None):
    obj = json.loads(data.decode('utf-8'))
    return (json.dumps(scrub(obj, secrets), ensure_ascii=False, indent=1) + '\n').encode('utf-8')


def is_text_name(name):
    return name.lower().endswith(TEXT_SUFFIX)


def scrub_zip(src, dst, secrets=None):
    """Copy a ZIP, scrubbing every text entry. Returns (entries, {kind: count})."""
    findings = {}
    entries = 0
    tmp = dst + '.tmp'
    with zipfile.ZipFile(src) as zin, zipfile.ZipFile(tmp, 'w', zipfile.ZIP_DEFLATED) as zout:
        for item in zin.infolist():
            data = zin.read(item.filename)
            if is_text_name(item.filename):
                txt = data.decode('utf-8', 'replace')
                for k, n in leaks(txt).items():
                    findings[k] = findings.get(k, 0) + n
                data = scrub_text(txt, secrets).encode('utf-8')
            zout.writestr(item, data)
            entries += 1
    os.replace(tmp, dst)
    return entries, findings


def scrub_path(src, dst=None, secrets=None):
    if src.lower().endswith('.zip'):
        return scrub_zip(src, dst or src, secrets)
    with open(src, 'rb') as fh:
        data = fh.read()
    if src.lower().endswith(('.json', '.jsonl')):
        out = scrub_json_bytes(data, secrets)
    else:
        txt = data.decode('utf-8', 'replace')
        out = scrub_text(txt, secrets).encode('utf-8')
    with open(dst or src, 'wb') as fh:
        fh.write(out)
    return (1, leaks(data.decode('utf-8', 'replace')))


def check_path(src):
    if src.lower().endswith('.zip'):
        findings = {}
        with zipfile.ZipFile(src) as z:
            for item in z.infolist():
                if not is_text_name(item.filename):
                    continue
                for k, n in leaks(z.read(item.filename).decode('utf-8', 'replace')).items():
                    findings[k] = findings.get(k, 0) + n
        return findings
    with open(src, 'rb') as fh:
        return leaks(fh.read().decode('utf-8', 'replace'))


def main(argv):
    if len(argv) < 2 or argv[0] not in ('check', 'scrub'):
        print(__doc__ or 'usage: redact_evidence.py check|scrub PATH [OUT]')
        return 2
    cmd, src = argv[0], argv[1]
    if cmd == 'check':
        found = check_path(src)
        print(json.dumps({'path': src, 'leaks': found}, ensure_ascii=False))
        return 1 if found else 0
    dst = argv[2] if len(argv) > 2 else None
    entries, found = scrub_path(src, dst)
    print(json.dumps({'path': dst or src, 'entries': entries, 'before': found},
                     ensure_ascii=False))
    after = check_path(dst or src)
    if after:
        print(json.dumps({'after': after}, ensure_ascii=False))
        return 1
    return 0


if __name__ == '__main__':
    sys.exit(main(sys.argv[1:]))
