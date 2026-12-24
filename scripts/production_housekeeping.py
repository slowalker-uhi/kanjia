#!/usr/bin/env python3
# -*- coding: utf-8 -*-
'''Bounded, allowlisted production housekeeping for Kanjia.

Runs on the production host (root), not inside the app container. Subcommands:

  inventory                 read-only facts (JSON to stdout)
  plan                      build an immutable, allowlisted cleanup plan (dry run)
  apply <plan_id>           re-validate the plan, then delete only listed items
  verify                    re-inventory, verify every recovery point, write the summary
  backup                    create one consistent, verified backup set
  status                    write the redacted summary from a fresh inventory
  record-deploy ...         record the verified current/rollback image pair

Safety rules (Round 64 hardening):
  * Image identity is the canonical full sha256:<64hex> id everywhere; short
    ids are display only. Tags are never used for identity (a tag can be
    re-pointed at another image).
  * Every query (docker / statvfs / dir walk / DB) fails closed: an incomplete
    inventory never produces a cleanup plan and never reports status ok.
  * A backup set is valid only after its real files are verified: exact file
    set, regular non-symlink files, byte sizes, SHA-256 of DB and config,
    SQLite integrity_check, readable schema and a consistent manifest.
  * Images: only kanjia:<tag> images, never the running image, never the
    recorded rollback image, never images referenced by any container; when
    the rollback image is unknown no image is deleted. docker rmi by full id.
  * Backups: protect pinned sets, the newest two complete valid sets, and
    every valid set matching the current or rollback image. Also keep the
    newest AUTO_BACKUP_MAX sets while they are within the age limit. When
    the protected bytes exceed AUTO_BACKUP_MAX_BYTES the plan and summary
    report over_budget and the protected sets are kept; protected sets are
    never deleted to satisfy a byte target.
  * apply takes a real OS lock (flock) held for the whole command, re-reads
    the inventory and rebuilds the plan for every item, and refuses expired
    plans.
  * backup writes one auto set atomically: SQLite online backup, config,
    compose/deployment info, manifest, verification, fsync, atomic rename.
'''
import argparse
import datetime as dt
import hashlib
import json
import os
import secrets
import shutil
import sqlite3
import stat
import subprocess
import sys
import tempfile
import time
from urllib.parse import quote

try:
    import fcntl
except ImportError:  # pragma: no cover - Windows test hosts
    fcntl = None
try:
    import msvcrt
except ImportError:  # pragma: no cover - POSIX hosts
    msvcrt = None

ROOT = os.environ.get('KANJIA_HK_ROOT', '/vol5/1000/kanjia')
DATA = os.path.join(ROOT, 'data')
DB = os.path.join(DATA, 'kanjia.db')
CONFIG = os.path.join(ROOT, 'config.yaml')
BACKUPS = os.path.join(ROOT, 'backups')
AUTOBACK = os.path.join(BACKUPS, 'auto')
STATE = os.path.join(ROOT, 'maintenance', 'housekeeping')
SUMMARY = os.path.join(ROOT, 'maintenance', 'housekeeping-summary.json')
LOCK = os.path.join(STATE, 'lock')
DEPLOY_STATE = os.path.join(STATE, 'rollback.json')
BACKUP_STATE = os.path.join(STATE, 'backup-state.json')
PLAN_TTL_MS = 10 * 60 * 1000
AUTO_BACKUP_MAX = 3
AUTO_BACKUP_MAX_AGE_DAYS = 30
AUTO_BACKUP_MAX_AGE_MS = AUTO_BACKUP_MAX_AGE_DAYS * 24 * 3600 * 1000
AUTO_BACKUP_MAX_BYTES = 6 << 30
BACKUP_INTERVAL_HOURS = 24
SUMMARY_STALE_MS = 3600 * 1000
TAR_MIN_AGE_S = 24 * 3600
SCHEMA_VERSION = 1
MANIFEST_MAX_BYTES = 1 << 20
# Space accounting: this tool only knows the logical/apparent size of the
# items it removes. Same-volume exclusive physical reclaim is not measured.
SPACE_ACCOUNTING_BASIS = 'removed_item_logical_bytes; physical reclaim not measured'
SCHEDULER_TIMER_UNIT = 'kanjia-housekeeping.timer'
SCHEDULER_CRON_MARKER = b'production_housekeeping.py'
SCHEDULER_CRON_DIRS = ('/etc/cron.d', '/etc/cron.daily', '/etc/cron.hourly')
SCHEDULER_WANTS_DIRS = ('/etc/systemd/system/timers.target.wants',
                        '/lib/systemd/system/timers.target.wants',
                        '/usr/lib/systemd/system/timers.target.wants')
TAB = chr(9)

USAGE_PARTS = [
    ('recordings', os.path.join(DATA, 'recordings')),
    ('clips', os.path.join(DATA, 'clips')),
    ('thumbs', os.path.join(DATA, 'thumbs')),
    ('database', os.path.join(DATA, 'kanjia.db')),
    ('cache', os.path.join(DATA, 'cache')),
    ('backups', BACKUPS),
    ('models', os.path.join(ROOT, 'models')),
    ('logs', os.path.join(ROOT, 'logs')),
    ('docker', os.path.join(ROOT, 'docker')),
]

HEX = '0123456789abcdef'


class HkError(Exception):
    '''A read/validation step failed; callers must fail closed.'''


def now_ms():
    return int(time.time() * 1000)


def run(cmd, timeout=60):
    try:
        p = subprocess.run(cmd, stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=timeout)
        return p.returncode, p.stdout.decode('utf-8', 'replace'), p.stderr.decode('utf-8', 'replace')
    except Exception as e:  # noqa: BLE001
        return 127, '', str(e)


def run_ok(cmd, timeout=60, what=''):
    rc, out, err = run(cmd, timeout)
    if rc != 0:
        raise HkError('%s failed (rc=%d): %s' % (what or cmd[0], rc, (err or out).strip()[:200]))
    return out


def image_hex(ref):
    '''Return the hex part of an image id (12..64 chars) or an empty string.
    Tags and names are rejected: a tag can be re-pointed at another image.'''
    if not isinstance(ref, str):
        return ''
    s = ref.strip().lower()
    if s.startswith('sha256:'):
        s = s[7:]
    if 12 <= len(s) <= 64 and all(c in HEX for c in s):
        return s
    return ''


def canonical_image_id(ref):
    h = image_hex(ref)
    return 'sha256:' + h if len(h) == 64 else ''


def display_image_id(ref):
    h = image_hex(ref)
    return h[:12] if h else ''


def same_image(a, b):
    '''Identity comparison for image ids. A 12+ char short id matches its full
    id by prefix; tags never match anything.'''
    ha, hb = image_hex(a), image_hex(b)
    if not ha or not hb:
        return False
    if len(ha) == len(hb):
        return ha == hb
    short, long_ = (ha, hb) if len(ha) < len(hb) else (hb, ha)
    return long_.startswith(short)


def dir_size(path):
    '''Returns (bytes, ok). A regular file is its size; a missing path is
    (0, True) only when the caller treats absence as normal. Any walk/stat
    error makes ok False so the caller can mark usage incomplete.'''
    total = 0
    try:
        st = os.lstat(path)
        if stat.S_ISREG(st.st_mode):
            return st.st_size, True
        if stat.S_ISLNK(st.st_mode) or not stat.S_ISDIR(st.st_mode):
            return 0, True
        for base, dirs, files in os.walk(path, onerror=lambda e: (_ for _ in ()).throw(e)):
            dirs[:] = [d for d in dirs if not os.path.islink(os.path.join(base, d))]
            for f in files:
                try:
                    st = os.lstat(os.path.join(base, f))
                except OSError:
                    return total, False
                if stat.S_ISREG(st.st_mode):
                    total += st.st_size
    except FileNotFoundError:
        return 0, True
    except OSError:
        return total, False
    return total, True


def sha256_file(path, limit=None):
    h = hashlib.sha256()
    n = 0
    with open(path, 'rb') as f:
        while True:
            b = f.read(1 << 20)
            if not b:
                break
            h.update(b)
            n += len(b)
            if limit and n >= limit:
                break
    return h.hexdigest()


def sha256_bytes(data):
    return hashlib.sha256(data).hexdigest()


def _is_regular_file(path, max_bytes=None):
    try:
        st = os.lstat(path)
    except OSError:
        return False
    if stat.S_ISLNK(st.st_mode) or not stat.S_ISREG(st.st_mode):
        return False
    if max_bytes is not None and st.st_size > max_bytes:
        return False
    return True


def _sqlite_uri(path, query):
    p = os.path.abspath(path).replace(os.sep, '/')
    if not p.startswith('/'):
        p = '/' + p
    return 'file:' + quote(p, safe='/:') + '?' + query


def _fsync_file(path):
    # Windows rejects FlushFileBuffers on a read-only handle; open read/write
    # there so the fsync actually flushes the new bytes.
    flags = os.O_RDONLY if os.name != 'nt' else os.O_RDWR
    fd = os.open(path, flags)
    try:
        os.fsync(fd)
    finally:
        os.close(fd)


def _fsync_dir(path):
    try:
        fd = os.open(path, os.O_RDONLY)
    except OSError:
        return
    try:
        os.fsync(fd)
    except OSError:
        pass
    finally:
        os.close(fd)


def _config_looks_valid(data):
    '''Minimal stdlib YAML sanity check: UTF-8, non-empty, no NUL, at least one
    top-level key, and no tab-indented lines.'''
    try:
        text = data.decode('utf-8')
    except UnicodeDecodeError:
        return False
    if not text.strip() or chr(0) in text:
        return False
    keys = 0
    for line in text.splitlines():
        if not line.strip() or line.lstrip().startswith('#'):
            continue
        if line.startswith(chr(9)):
            return False
        first = line[:1]
        if first not in (' ', '-') and ':' not in line:
            return False
        if first not in (' ', '-') and ':' in line:
            keys += 1
    return keys > 0


def docker_images():
    fmt = TAB.join(['{{.Repository}}', '{{.Tag}}', '{{.ID}}', '{{.Size}}', '{{.CreatedAt}}'])
    out = run_ok(['docker', 'images', '--no-trunc', '--format', fmt], 30, 'docker images')
    rows = []
    for line in out.splitlines():
        parts = line.split(TAB)
        if len(parts) < 5 or parts[0] != 'kanjia':
            continue
        full = canonical_image_id(parts[2])
        if not full:
            raise HkError('docker image id is not a canonical full sha256 id')
        rows.append({'tag': parts[1], 'id': full, 'size': parts[3], 'created': parts[4]})
    return rows


def docker_containers():
    fmt = TAB.join(['{{.Names}}', '{{.Image}}', '{{.Status}}'])
    out = run_ok(['docker', 'ps', '-a', '--format', fmt], 30, 'docker ps')
    rows = []
    for line in out.splitlines():
        parts = line.split(TAB)
        if len(parts) >= 3:
            rows.append({'name': parts[0], 'image': parts[1], 'status': parts[2]})
    return rows


def container_image():
    fmt = TAB.join(['{{.Config.Image}}', '{{.Image}}'])
    out = run_ok(['docker', 'inspect', 'kanjia', '--format', fmt], 30, 'docker inspect kanjia')
    parts = out.strip().split(TAB)
    if len(parts) < 2:
        raise HkError('kanjia container image unknown')
    full = canonical_image_id(parts[1])
    if not full:
        raise HkError('kanjia container image id is not canonical')
    return {'tag': parts[0], 'image': full}


def image_identity(ref):
    '''Verify a full image id by inspecting the id itself (never a tag).'''
    full = canonical_image_id(ref)
    if not full:
        return ''
    rc, out, _ = run(['docker', 'image', 'inspect', full, '--format', '{{.Id}}'], 30)
    if rc != 0:
        return ''
    got = canonical_image_id(out.strip())
    return got if got == full else ''


def resolve_image_id(ref):
    '''Resolve a full sha256 id or a unique 12+ hex prefix to a full image id.
    Tags are never accepted as identity.'''
    h = image_hex(ref)
    if not h:
        return ''
    if len(h) == 64:
        return image_identity('sha256:' + h)
    imgs = docker_images()
    matches = [i for i in imgs if image_hex(i['id']).startswith(h)]
    if len(matches) != 1:
        return ''
    full = canonical_image_id(matches[0]['id'])
    return image_identity(full) if full else ''


def container_refs():
    '''Every canonical image id referenced by any container (running or not).'''
    out = run_ok(['docker', 'ps', '-aq'], 30, 'docker ps -aq')
    ids = [x for x in out.split() if x]
    if not ids:
        return set()
    out = run_ok(['docker', 'inspect', '--format', '{{.Image}}', *ids], 30, 'docker inspect containers')
    refs = set()
    for line in out.splitlines():
        line = line.strip()
        if not line:
            continue
        full = canonical_image_id(line)
        if not full:
            raise HkError('container references a non-canonical image id')
        refs.add(full)
    return refs


def read_deploy_state():
    try:
        st = os.lstat(DEPLOY_STATE)
    except OSError:
        return None
    if stat.S_ISLNK(st.st_mode) or not stat.S_ISREG(st.st_mode) or st.st_size > 64 << 10:
        return None
    try:
        with open(DEPLOY_STATE, encoding='utf-8') as f:
            m = json.load(f)
    except Exception:  # noqa: BLE001
        return None
    cur = m.get('current') or {}
    rb = m.get('rollback') or {}
    if not (isinstance(cur.get('id'), str) and image_hex(cur.get('id')) and isinstance(rb.get('id'), str) and image_hex(rb.get('id'))):
        return None
    return m


def legacy_backups():
    rows = []
    try:
        for name in sorted(os.listdir(BACKUPS)):
            p = os.path.join(BACKUPS, name)
            if not os.path.isfile(p) or os.path.islink(p):
                continue
            if not (name.startswith('kanjia-') and name.endswith('.db')):
                continue
            st = os.lstat(p)
            rows.append({'name': name, 'bytes': st.st_size, 'mtime_ms': int(st.st_mtime * 1000)})
    except OSError:
        pass
    return rows

def _manifest_image_id(value):
    h = image_hex(value)
    return 'sha256:' + h if len(h) == 64 else ''


def _verify_backup_set(d, name):
    '''Full verification of one automatic backup set. Returns (valid, reason, manifest).'''
    mp = os.path.join(d, 'manifest.json')
    if not _is_regular_file(mp, MANIFEST_MAX_BYTES):
        return False, 'manifest missing', None
    try:
        with open(mp, encoding='utf-8') as f:
            m = json.load(f)
    except Exception:  # noqa: BLE001
        return False, 'manifest invalid', None
    if not isinstance(m, dict):
        return False, 'manifest invalid', None
    if m.get('schema_version') != 1:
        return False, 'manifest schema', m
    if m.get('backup_id') != name:
        return False, 'manifest id mismatch', m
    if not isinstance(m.get('created_at_ms'), int) or m['created_at_ms'] <= 0:
        return False, 'manifest created_at', m
    if not isinstance(m.get('tag'), str) or not (m['tag'].startswith('v') or m['tag'].startswith('kanjia:')):
        return False, 'manifest tag', m
    image_id = _manifest_image_id(m.get('image_id'))
    if not image_id:
        return False, 'manifest image', m
    if not isinstance(m.get('pinned'), bool) or not isinstance(m.get('auto'), bool):
        return False, 'manifest flags', m
    if m.get('auto') is not True:
        return False, 'not an automatic set', m
    dbp = os.path.join(d, 'kanjia.db')
    cfgp = os.path.join(d, 'config.yaml')
    for p in (dbp, cfgp):
        if not _is_regular_file(p):
            return False, 'missing %s' % os.path.basename(p), m
        if os.path.getsize(p) <= 0:
            return False, 'empty %s' % os.path.basename(p), m
    if not isinstance(m.get('db_bytes'), int) or m['db_bytes'] != os.path.getsize(dbp):
        return False, 'db size mismatch', m
    if not isinstance(m.get('db_sha256'), str) or sha256_file(dbp) != m['db_sha256']:
        return False, 'db sha256 mismatch', m
    if not isinstance(m.get('config_sha256'), str) or len(m['config_sha256']) != 64:
        return False, 'config sha256 missing', m
    if sha256_file(cfgp) != m['config_sha256']:
        return False, 'config sha256 mismatch', m
    try:
        with open(cfgp, 'rb') as f:
            if not _config_looks_valid(f.read()):
                return False, 'config does not parse', m
    except OSError:
        return False, 'config unreadable', m
    try:
        # immutable=1: verifying a backup set must never create -wal/-shm
        # sidecars inside the set.
        con = sqlite3.connect(_sqlite_uri(dbp, 'mode=ro&immutable=1'), uri=True, timeout=20)
        try:
            row = con.execute('PRAGMA integrity_check').fetchone()
            if not row or row[0] != 'ok':
                return False, 'db integrity_check failed', m
            con.execute('SELECT count(*) FROM sqlite_master').fetchone()
        finally:
            con.close()
    except Exception:  # noqa: BLE001
        return False, 'db unreadable', m
    dep = os.path.join(d, 'deployment.json')
    if os.path.lexists(dep):
        if not _is_regular_file(dep, MANIFEST_MAX_BYTES):
            return False, 'bad deployment info', m
        want = m.get('deployment_sha256')
        if not isinstance(want, str) or len(want) != 64 or sha256_file(dep) != want:
            return False, 'deployment sha256 mismatch', m
        try:
            with open(dep, encoding='utf-8') as f:
                dj = json.load(f)
        except Exception:  # noqa: BLE001
            return False, 'deployment invalid', m
        if not isinstance(dj, dict) or _manifest_image_id(dj.get('image_id')) != image_id:
            return False, 'deployment image mismatch', m
    elif m.get('deployment_sha256'):
        return False, 'deployment missing', m
    comp = os.path.join(d, 'docker-compose.yml')
    if os.path.lexists(comp):
        if not _is_regular_file(comp, 4 << 20):
            return False, 'bad compose file', m
        want = m.get('compose_sha256')
        if not isinstance(want, str) or len(want) != 64 or sha256_file(comp) != want:
            return False, 'compose sha256 mismatch', m
    elif m.get('compose_sha256'):
        return False, 'compose missing', m
    allowed = ('manifest.json', 'kanjia.db', 'config.yaml', 'deployment.json', 'docker-compose.yml')
    try:
        for f in os.listdir(d):
            p = os.path.join(d, f)
            if f in ('kanjia.db-wal', 'kanjia.db-shm'):
                if not _is_regular_file(p):
                    return False, 'bad sidecar %s' % f, m
                if f == 'kanjia.db-wal' and os.path.getsize(p) > 0:
                    return False, 'unexpected non-empty wal in set', m
                continue
            if f not in allowed:
                return False, 'unexpected file in set', m
            if not _is_regular_file(p):
                return False, 'bad file %s' % f, m
    except OSError:
        return False, 'set unreadable', m
    return True, '', m


def _db_schema_version(db_path, immutable=False):
    '''Read schema_version.v from a Kanjia SQLite database. None = unknown.'''
    query = 'mode=ro&immutable=1' if immutable else 'mode=ro'
    try:
        con = sqlite3.connect(_sqlite_uri(db_path, query), uri=True, timeout=10)
        try:
            row = con.execute('SELECT v FROM schema_version LIMIT 1').fetchone()
        finally:
            con.close()
    except Exception:  # noqa: BLE001
        return None
    if row and isinstance(row[0], int) and not isinstance(row[0], bool):
        return row[0]
    return None


def _live_schema_version():
    return _db_schema_version(DB)


def _current_config_sha():
    try:
        return sha256_file(CONFIG)
    except OSError:
        return None


def annotate_restore_readiness(sets, image_ids, now, live_schema=None, live_config_sha=None):
    '''Annotate backup set rows with restore-readiness fields.

    restore_ready is true only when the set verifies (manifest/hash/sqlite)
    and an image with the same full id is present (image_ids is the list of
    locally available full image ids; None = inventory unknown).
    schema_match/config_match are reported separately; a mismatch is a
    warning, not a hidden failure, because the set carries its own config.
    '''
    for s in sets:
        valid = bool(s.get('valid'))
        reasons = []
        warnings = []
        if not valid:
            reasons.append('set_invalid')
        created = _int_or_none(s.get('created_at_ms'))
        age_ms = (now - created) if (created is not None and created > 0) else None
        if valid and age_ms is None:
            reasons.append('created_at_unknown')
        image_id = s.get('image_id') or ''
        if image_ids is None:
            image_compatible = None
            if valid:
                reasons.append('image_inventory_unknown')
        else:
            image_compatible = bool(image_id) and any(same_image(image_id, i) for i in image_ids)
            if valid and not image_compatible:
                reasons.append('image_missing')
        schema_v = s.get('schema_version')
        schema_match = None
        if valid:
            if schema_v is None or live_schema is None:
                warnings.append('schema_unknown')
            elif schema_v == live_schema:
                schema_match = True
            else:
                schema_match = False
                warnings.append('schema_mismatch')
        cfg = s.get('config_sha256') or ''
        config_match = None
        if valid:
            if not cfg or not live_config_sha:
                warnings.append('config_unknown')
            elif cfg == live_config_sha:
                config_match = True
            else:
                config_match = False
                warnings.append('config_changed')
        s['restore_ready'] = valid and not reasons
        s['image_compatible'] = image_compatible
        s['age_ms'] = age_ms
        s['schema_match'] = schema_match
        s['config_match'] = config_match
        s['reasons'] = reasons
        s['warnings'] = warnings
    return sets


def probe_scheduler(cron_dirs=None, wants_dirs=None):
    '''Read-only probe for a real host scheduler entry.

    Returns (installed, kind, evidence). No entry found -> (False, None, None);
    callers must then report scheduler_installed=false and only an estimate.
    '''
    for d in (wants_dirs if wants_dirs is not None else SCHEDULER_WANTS_DIRS):
        p = os.path.join(d, SCHEDULER_TIMER_UNIT)
        if os.path.islink(p) or os.path.isfile(p):
            return True, 'systemd-timer', p
    for d in (cron_dirs if cron_dirs is not None else SCHEDULER_CRON_DIRS):
        try:
            names = sorted(os.listdir(d))
        except OSError:
            continue
        for name in names:
            p = os.path.join(d, name)
            try:
                if not os.path.isfile(p):
                    continue
                with open(p, 'rb') as f:
                    data = f.read(64 * 1024)
            except OSError:
                continue
            if SCHEDULER_CRON_MARKER in data and b'backup' in data:
                return True, 'cron', p
    return False, None, None


def backup_sets(ctx=None):
    rows = []
    if not os.path.isdir(AUTOBACK):
        return rows
    try:
        names = sorted(os.listdir(AUTOBACK))
    except OSError:
        return rows
    for name in names:
        if name.startswith('.'):
            continue
        d = os.path.join(AUTOBACK, name)
        if os.path.islink(d) or not os.path.isdir(d):
            continue
        try:
            valid, reason, m = _verify_backup_set(d, name)
        except Exception:  # noqa: BLE001
            valid, reason, m = False, 'verification error', None
        m = m or {}
        b, _ = dir_size(d)
        rows.append({
            'id': name, 'valid': valid, 'reason': reason, 'bytes': b,
            'created_at_ms': m.get('created_at_ms') or 0,
            'tag': m.get('tag') or '', 'pinned': bool(m.get('pinned')),
            'auto': bool(m.get('auto')),
            'db_sha256': m.get('db_sha256') or '',
            'image_id': _manifest_image_id(m.get('image_id')) or (m.get('image_id') or ''),
            'config_sha256': m.get('config_sha256') or '',
            'schema_version': _db_schema_version(os.path.join(d, 'kanjia.db'), immutable=True) if valid else None,
        })
    # Always annotate: without an image inventory a valid set is NOT a
    # known-restorable point (restore_ready stays false, reason recorded).
    ctx = ctx if isinstance(ctx, dict) else {}
    annotate_restore_readiness(rows, ctx.get('image_ids'), now_ms(),
                               ctx.get('live_schema'), ctx.get('live_config_sha'))
    return rows


def temp_tars():
    rows = []
    try:
        for name in sorted(os.listdir('/tmp')):
            if not (name.startswith('kanjia-image-') and name.endswith('.tar')):
                continue
            p = os.path.join('/tmp', name)
            st = os.lstat(p)
            if not stat.S_ISREG(st.st_mode) or stat.S_ISLNK(st.st_mode):
                continue
            if st.st_uid not in (0, os.getuid()):
                continue
            rows.append({'name': name, 'path': p, 'bytes': st.st_size, 'mtime_ms': int(st.st_mtime * 1000)})
    except (OSError, AttributeError):
        pass
    return rows


def current_env_tag():
    envp = os.path.join(ROOT, 'docker', '.env')
    try:
        for line in open(envp, encoding='utf-8'):
            if line.strip().startswith('KANJIA_TAG='):
                return line.strip().split('=', 1)[1].strip()
    except OSError:
        pass
    return ''


def _empty_inventory(errors, parts, known):
    return {
        'schema_version': SCHEMA_VERSION, 'generated_at_ms': now_ms(), 'root': ROOT,
        'complete': False, 'errors': errors,
        'volume': {'total_bytes': 0, 'used_bytes': 0, 'free_bytes': 0, 'mount': 'unknown', 'known': False},
        'project_usage': {'total_bytes': known, 'complete': False, 'parts': parts},
        'images': {'kanjia_count': 0, 'total_bytes': 0, 'current_tag': '', 'current_id': '',
                   'rollback_tag': '', 'rollback_id': '', 'rollback_known': False, 'list': []},
        'containers': [], 'env_tag': '', 'log_config': '',
        'backups': {'sets': [], 'legacy': [], 'auto_max': AUTO_BACKUP_MAX,
                    'max_age_days': AUTO_BACKUP_MAX_AGE_DAYS, 'max_bytes': AUTO_BACKUP_MAX_BYTES},
        'temp_tars': [], 'lock_present': os.path.exists(LOCK), 'lock_held': lock_is_held(),
    }


def inventory():
    errors = []
    try:
        st = os.statvfs(ROOT)
        total = st.f_blocks * st.f_frsize
        free = st.f_bavail * st.f_frsize
        used = total - st.f_bfree * st.f_frsize
        vol_ok = True
    except (OSError, AttributeError) as e:
        total = free = used = 0
        vol_ok = False
        errors.append('statvfs: %s' % e)
    parts = []
    known = 0
    complete = vol_ok
    for key, path in USAGE_PARTS:
        b, ok = dir_size(path)
        if not ok:
            complete = False
            errors.append('dir_size %s' % key)
        known += b
        parts.append({'key': key, 'bytes': b, 'ok': ok})
    for extra in ('kanjia.db-wal', 'kanjia.db-shm'):
        try:
            st = os.lstat(os.path.join(DATA, extra))
            if stat.S_ISREG(st.st_mode):
                known += st.st_size
                for p in parts:
                    if p['key'] == 'database':
                        p['bytes'] += st.st_size
        except OSError:
            pass
    other = 0
    try:
        for name in os.listdir(DATA):
            if name in ('recordings', 'clips', 'thumbs', 'cache', 'kanjia.db', 'kanjia.db-wal', 'kanjia.db-shm'):
                continue
            b, ok = dir_size(os.path.join(DATA, name))
            if not ok:
                complete = False
                errors.append('dir_size other')
            other += b
    except OSError as e:
        complete = False
        errors.append('list data: %s' % e)
    parts.append({'key': 'other', 'bytes': other, 'ok': True})
    known += other

    try:
        imgs = docker_images()
        containers = docker_containers()
        cur = container_image()
        refs = container_refs()
    except HkError as e:
        errors.append(str(e))
        return _empty_inventory(errors, parts, known)
    cur_id = canonical_image_id(cur['image'])
    if not cur_id:
        errors.append('current image id is not canonical')
        return _empty_inventory(errors, parts, known)
    state = read_deploy_state()
    rb_id = ''
    rb_tag = ''
    rollback_known = False
    if state:
        sc = (state.get('current') or {}).get('id', '')
        sr = (state.get('rollback') or {}).get('id', '')
        if same_image(sc, cur_id):
            matches = [i for i in imgs if same_image(i['id'], sr)]
            if len(matches) == 1 and not same_image(matches[0]['id'], cur_id):
                rb_id = matches[0]['id']
                rb_tag = matches[0]['tag']
                rollback_known = True
    rollback = {'id': rb_id, 'tag': rb_tag} if rollback_known else None

    rc, mount_out, _ = run(['findmnt', '-n', '-o', 'SOURCE,FSTYPE', '-T', ROOT], 15)
    rc2, log_out, _ = run(['docker', 'inspect', 'kanjia', '--format', '{{.HostConfig.LogConfig.Type}} {{json .HostConfig.LogConfig.Config}}'], 15)
    if rc != 0:
        errors.append('findmnt')
    if rc2 != 0:
        errors.append('docker inspect log config')
    if errors:
        complete = False

    return {
        'schema_version': SCHEMA_VERSION,
        'generated_at_ms': now_ms(),
        'root': ROOT,
        'complete': complete,
        'errors': errors,
        'volume': {'total_bytes': total, 'used_bytes': used, 'free_bytes': free, 'known': vol_ok,
                   'mount': mount_out.strip() if rc == 0 else 'unknown'},
        'project_usage': {'total_bytes': known, 'complete': complete, 'parts': parts},
        'images': {
            'kanjia_count': len(imgs),
            'total_bytes': sum(parse_size(i['size']) for i in imgs),
            'current_tag': cur['tag'],
            'current_id': cur_id,
            'rollback_tag': (rollback or {}).get('tag', ''),
            'rollback_id': (rollback or {}).get('id', ''),
            'rollback_known': rollback_known,
            'list': [{'tag': i['tag'], 'id': i['id'], 'short_id': display_image_id(i['id']),
                      'size': i['size'], 'created': i['created'],
                      'current': same_image(i['id'], cur_id),
                      'rollback': bool(rb_id) and same_image(i['id'], rb_id),
                      'container_ref': any(same_image(i['id'], r) for r in refs)} for i in imgs],
        },
        'containers': containers,
        'env_tag': current_env_tag(),
        'log_config': log_out.strip() if rc2 == 0 else '',
        'backups': {
            'sets': backup_sets({'image_ids': [i['id'] for i in imgs],
                                 'live_schema': _live_schema_version(),
                                 'live_config_sha': _current_config_sha()}),
            'legacy': legacy_backups(),
            'auto_max': AUTO_BACKUP_MAX,
            'max_age_days': AUTO_BACKUP_MAX_AGE_DAYS,
            'max_bytes': AUTO_BACKUP_MAX_BYTES,
        },
        'temp_tars': temp_tars(),
        'lock_present': os.path.exists(LOCK),
        'lock_held': lock_is_held(),
    }


def parse_size(s):
    try:
        s = s.strip()
        mult = 1
        if s.endswith('GB'):
            mult, s = 1 << 30, s[:-2]
        elif s.endswith('MB'):
            mult, s = 1 << 20, s[:-2]
        elif s.endswith('kB'):
            mult, s = 1 << 10, s[:-2]
        elif s.endswith('B'):
            s = s[:-1]
        return int(float(s) * mult)
    except Exception:  # noqa: BLE001
        return 0


def backup_protection(inv):
    '''Return (protected, candidates, protected_bytes, over_budget, reason).
    protected maps set id -> why it must be kept. candidates is a list of
    (set, why) for valid sets that may be deleted.'''
    sets = ((inv.get('backups') or {}).get('sets') or [])
    images = inv.get('images') or {}
    cur_id = canonical_image_id(images.get('current_id', ''))
    rb_id = canonical_image_id(images.get('rollback_id', ''))
    rb_known = bool(images.get('rollback_known'))
    valid = [s for s in sets if s.get('valid')]
    valid.sort(key=lambda s: (s.get('created_at_ms') or 0, s.get('id') or ''), reverse=True)
    now = inv.get('generated_at_ms') or now_ms()
    protected = {}
    for s in valid:
        if s.get('pinned'):
            protected[s['id']] = 'pinned'
    for s in valid[:2]:
        protected.setdefault(s['id'], 'minimum restore point (newest two)')
    if cur_id:
        for s in valid:
            if same_image(s.get('image_id', ''), cur_id):
                protected.setdefault(s['id'], 'matches current image')
    if rb_known and rb_id:
        for s in valid:
            if same_image(s.get('image_id', ''), rb_id):
                protected.setdefault(s['id'], 'matches rollback image')
    if not rb_known:
        for s in valid:
            protected.setdefault(s['id'], 'rollback image unknown')
    candidates = []
    for i, s in enumerate(valid):
        if s['id'] in protected:
            continue
        age_ms = now - (s.get('created_at_ms') or 0)
        age_days = age_ms / 86400000.0
        if i < AUTO_BACKUP_MAX and age_days <= AUTO_BACKUP_MAX_AGE_DAYS:
            protected[s['id']] = 'within retention (count/age)'
        else:
            why = []
            if i >= AUTO_BACKUP_MAX:
                why.append('beyond count %d' % AUTO_BACKUP_MAX)
            if age_days > AUTO_BACKUP_MAX_AGE_DAYS:
                why.append('older than %d days' % AUTO_BACKUP_MAX_AGE_DAYS)
            candidates.append((s, ', '.join(why) or 'not protected'))
    kept = sum(int(s.get('bytes') or 0) for s in valid if s['id'] in protected)
    over = kept > AUTO_BACKUP_MAX_BYTES
    reason = ''
    if over:
        reason = ('protected backups exceed AUTO_BACKUP_MAX_BYTES: protected_bytes=%d > max_bytes=%d '
                  '(protected_sets=%d); protected sets are kept and are never deleted to meet the cap'
                  % (kept, AUTO_BACKUP_MAX_BYTES, len(protected)))
    return protected, candidates, kept, over, reason


def build_plan(inv):
    if not inv.get('complete'):
        raise HkError('inventory incomplete: ' + '; '.join(inv.get('errors') or []))
    images = inv.get('images') or {}
    cur_id = canonical_image_id(images.get('current_id', ''))
    if not cur_id:
        raise HkError('current image id is not canonical')
    rb_known = bool(images.get('rollback_known'))
    rb_id = canonical_image_id(images.get('rollback_id', ''))
    if rb_known and not rb_id:
        raise HkError('rollback image id is not canonical')
    if rb_known and same_image(rb_id, cur_id):
        raise HkError('rollback image equals current image')
    now = inv.get('generated_at_ms') or now_ms()
    protected_images = set()
    items = []
    for img in images.get('list') or []:
        iid = canonical_image_id(img.get('id', ''))
        if not iid:
            raise HkError('image id is not canonical: %r' % (img.get('id'),))
        is_cur = same_image(iid, cur_id)
        is_rb = rb_known and same_image(iid, rb_id)
        is_ref = bool(img.get('container_ref'))
        if is_cur or is_rb or is_ref or not rb_known:
            protected_images.add(iid)
            continue
        items.append({'kind': 'image', 'id': iid, 'short_id': display_image_id(iid),
                      'tag': img.get('tag') or '', 'bytes': parse_size(img.get('size', '')),
                      'reason': 'kanjia image not current, not rollback, not referenced'})
    protected, candidates, kept, over, over_reason = backup_protection(inv)
    for s, why in candidates:
        items.append({'kind': 'backup_set', 'id': s['id'], 'bytes': s.get('bytes') or 0,
                      'created_at_ms': s.get('created_at_ms') or 0,
                      'image_id': s.get('image_id') or '',
                      'db_sha256': s.get('db_sha256') or '',
                      'reason': 'auto backup set ' + why})
    cur_tag = images.get('current_tag') or ''
    short_tag = cur_tag.split(':')[-1] if ':' in cur_tag else cur_tag
    for t in inv.get('temp_tars') or []:
        p = t.get('path') or ''
        name = os.path.basename(p)
        if name == 'kanjia-image-%s.tar' % short_tag:
            continue
        if now - (t.get('mtime_ms') or 0) < TAR_MIN_AGE_S * 1000:
            continue
        items.append({'kind': 'temp_tar', 'id': p, 'bytes': t.get('bytes') or 0,
                      'mtime_ms': t.get('mtime_ms') or 0,
                      'reason': 'temporary image tar older than minimum age'})
    img_items = [i for i in items if i['kind'] == 'image']
    bk_items = [i for i in items if i['kind'] == 'backup_set']
    tar_items = [i for i in items if i['kind'] == 'temp_tar']
    return {
        'schema_version': SCHEMA_VERSION,
        'plan_id': 'plan-%d-%s' % (now, secrets.token_hex(4)),
        'created_at_ms': now,
        'expires_at_ms': now + PLAN_TTL_MS,
        'root': ROOT,
        'current_image': cur_id,
        'rollback_image': rb_id or '',
        'rollback_known': rb_known,
        'protected_images': sorted(protected_images),
        'protected_backups': sorted(protected),
        'protected_backup_bytes': kept,
        'protected_backup_detail': [
            {'id': sid, 'bytes': next((int(s.get('bytes') or 0) for s in ((inv.get('backups') or {}).get('sets') or []) if s.get('id') == sid), 0),
             'reason': protected[sid]} for sid in sorted(protected)],
        'over_budget': over,
        'over_budget_reason': over_reason,
        'items': items,
        'totals': {'count': len(items), 'bytes': sum(int(i.get('bytes') or 0) for i in items),
                   'images': len(img_items), 'backups': len(bk_items), 'tars': len(tar_items)},
    }


def load_json(path, default):
    try:
        with open(path, encoding='utf-8') as f:
            return json.load(f)
    except Exception:  # noqa: BLE001
        return default


def save_json_atomic(path, data, mode=0o600):
    d = os.path.dirname(path)
    if d:
        os.makedirs(d, exist_ok=True)
    tmp = path + '.tmp-%d-%s' % (os.getpid(), secrets.token_hex(4))
    fd = os.open(tmp, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, mode)
    try:
        with os.fdopen(fd, 'w', encoding='utf-8') as f:
            json.dump(data, f, ensure_ascii=False, indent=2, sort_keys=True)
            f.write(chr(10))
            f.flush()
            os.fsync(f.fileno())
        os.replace(tmp, path)
        _fsync_dir(d or '.')
    except Exception:
        try:
            os.unlink(tmp)
        except OSError:
            pass
        raise


def load_backup_state():
    m = load_json(BACKUP_STATE, {})
    return m if isinstance(m, dict) else {}


def _int_or_none(v):
    return v if isinstance(v, int) and not isinstance(v, bool) else None


def write_summary(inv, last_cleanup=None, plan=None, backup_state=None):
    now = now_ms()
    complete = bool(inv.get('complete'))
    images = inv.get('images') or {}
    bk = inv.get('backups') or {}
    sets = bk.get('sets') or []
    legacy = bk.get('legacy') or []
    valid_sets = [s for s in sets if s.get('valid')]
    invalid_sets = [s for s in sets if not s.get('valid')]
    rollback_known = bool(images.get('rollback_known')) if complete else None
    auto_sets = len(valid_sets) if complete else None
    invalid_count = len(invalid_sets) if complete else None
    valid_count = len(valid_sets) if complete else None
    restorable_sets = [s for s in sets if s.get('restore_ready') is True]
    restorable_count = len(restorable_sets) if complete else None
    minimum_restore_points = (restorable_count >= 2) if complete else None
    valid_bytes = sum(int(s.get('bytes') or 0) for s in valid_sets) if complete else None
    latest_valid_at = None
    if complete:
        stamps = [_int_or_none(s.get('created_at_ms')) for s in valid_sets]
        stamps = [v for v in stamps if v is not None]
        if stamps:
            latest_valid_at = max(stamps)
    latest_valid_age = (now - latest_valid_at) if latest_valid_at is not None else None
    temps = inv.get('temp_tars') if isinstance(inv.get('temp_tars'), list) else []
    temp_tar_summary = {
        'count': len(temps),
        'bytes': sum(max(0, _int_or_none(t.get('bytes')) or 0) for t in temps if isinstance(t, dict)),
    }
    legacy_files = len(legacy) if complete else None
    legacy_bytes = sum(int(s.get('bytes') or 0) for s in legacy) if complete else None
    total_bytes = (valid_bytes + legacy_bytes) if complete else None
    pinned = sum(1 for s in valid_sets if s.get('pinned')) if complete else None
    restore_points = None
    if complete:
        ordered = sorted(sets, key=lambda s: (-(int(s.get('created_at_ms') or 0)), str(s.get('id') or '')))
        restore_points = []
        for s in ordered[:32]:
            restore_points.append({
                'id': str(s.get('id') or ''),
                'valid': bool(s.get('valid')),
                'restore_ready': bool(s.get('restore_ready')),
                'image_compatible': s.get('image_compatible'),
                'image_id': s.get('image_id') or None,
                'created_at_ms': _int_or_none(s.get('created_at_ms')),
                'age_ms': _int_or_none(s.get('age_ms')),
                'schema_match': s.get('schema_match'),
                'config_match': s.get('config_match'),
                'reasons': [str(r) for r in (s.get('reasons') or [])][:8],
                'warnings': [str(r) for r in (s.get('warnings') or [])][:8],
                'pinned': bool(s.get('pinned')),
                'bytes': _int_or_none(s.get('bytes')),
            })
    protected_sets = None
    protected_bytes = None
    over_budget = None
    over_reason = None
    if complete:
        try:
            pmap, _cands, kept, over, reason = backup_protection(inv)
            protected_sets = len(pmap)
            protected_bytes = kept
            over_budget = over
            over_reason = reason or None
        except Exception:  # noqa: BLE001
            over_budget = None
    if isinstance(plan, dict):
        if 'over_budget' in plan:
            over_budget = bool(plan.get('over_budget'))
            over_reason = plan.get('over_budget_reason') or None
        if 'protected_backups' in plan:
            protected_sets = len(plan.get('protected_backups') or [])
        if 'protected_backup_bytes' in plan:
            protected_bytes = plan.get('protected_backup_bytes')
    lc = dict(last_cleanup or {})
    # Space accounting: logical bytes of removed items are known; physical
    # reclaim is only known when the caller measured it. A legacy freed_bytes
    # from an old plan file was a logical sum, never physical.
    logical = _int_or_none(lc.get('removed_item_logical_bytes'))
    physical = _int_or_none(lc.get('actual_physical_reclaim_bytes'))
    if physical is None and 'actual_physical_reclaim_bytes' not in lc:
        physical = _int_or_none(lc.get('actual_freed_bytes'))
    if logical is None and physical is None:
        old = _int_or_none(lc.get('freed_bytes'))
        if old is not None:
            logical = old
    estimate = _int_or_none(lc.get('planned_bytes'))
    delta = (physical - estimate) if (physical is not None and estimate is not None) else None
    bs = backup_state if isinstance(backup_state, dict) else load_backup_state()
    last_attempt = _int_or_none(bs.get('last_attempt_ms'))
    last_success = _int_or_none(bs.get('last_success_ms'))
    next_run_estimate = (last_attempt + BACKUP_INTERVAL_HOURS * 3600 * 1000) if last_attempt else None
    installed, sched_kind, sched_evidence = probe_scheduler()
    schedule = {
        'interval_hours': BACKUP_INTERVAL_HOURS,
        'scheduler_installed': bool(installed),
        'scheduler_kind': sched_kind,
        'scheduler_evidence': sched_evidence,
        'last_scheduled_trigger_ms': _int_or_none(bs.get('last_scheduled_trigger_ms')),
        'last_attempt_ms': last_attempt,
        'last_attempt_result': bs.get('last_result') if isinstance(bs.get('last_result'), str) else None,
        'last_success_ms': last_success,
        'last_backup_id': bs.get('last_backup_id') if isinstance(bs.get('last_backup_id'), str) else None,
        'last_error': bs.get('last_error') if isinstance(bs.get('last_error'), str) else None,
        'next_run_estimated_ms': next_run_estimate,
        'next_run_ms': None,
    }
    gen = inv.get('generated_at_ms')
    age_ms = (now - gen) if isinstance(gen, int) and gen > 0 else None
    freshness = {
        'generated_at_ms': gen if isinstance(gen, int) and gen > 0 else None,
        'age_ms': age_ms,
        'stale': (age_ms > SUMMARY_STALE_MS) if age_ms is not None else None,
    }
    status = 'partial'
    if (complete and images.get('current_id') and rollback_known and not invalid_count
            and minimum_restore_points and not over_budget):
        status = 'ok'
    safe_cleanable = None
    if isinstance(plan, dict):
        totals = plan.get('totals') or {}
        safe_cleanable = _int_or_none(totals.get('bytes'))
    vol = inv.get('volume') or {}
    vol_known = bool(vol.get('known'))
    volume = {k: (_int_or_none(vol.get(k)) if vol_known else None) for k in ('total_bytes', 'used_bytes', 'free_bytes')}
    volume['known'] = vol_known
    volume['alias'] = 'data-volume'
    lc_out = {
        'at_ms': _int_or_none(lc.get('at_ms')),
        'result': lc.get('result') if isinstance(lc.get('result'), str) else None,
        'freed_bytes': physical,
        'removed_item_logical_bytes': logical,
        'actual_physical_reclaim_bytes': physical,
        'actual_freed_bytes': physical,
        'planned_bytes': estimate,
        'estimate_freed_bytes': estimate,
        'removed_images': _int_or_none(lc.get('removed_images')),
        'removed_backups': _int_or_none(lc.get('removed_backups')),
        'removed_tars': _int_or_none(lc.get('removed_tars')),
    }
    summary = {
        'schema_version': SCHEMA_VERSION,
        'generated_at_ms': now,
        'status': status,
        'error': ('; '.join(inv.get('errors') or []) or None),
        'errors': inv.get('errors') or [],
        'rollback_known': rollback_known,
        'minimum_restore_points': minimum_restore_points,
        'invalid_sets': invalid_count,
        'valid_bytes': valid_bytes,
        'max_age_days': AUTO_BACKUP_MAX_AGE_DAYS,
        'safe_cleanable_bytes': safe_cleanable,
        'over_budget': over_budget,
        'over_budget_reason': over_reason,
        'estimate_freed_bytes': estimate,
        'actual_freed_bytes': physical,
        'removed_item_logical_bytes': logical,
        'actual_physical_reclaim_bytes': physical,
        'space_accounting_basis': SPACE_ACCOUNTING_BASIS,
        'freed_delta_bytes': delta,
        'freshness': freshness,
        'schedule': schedule,
        'volume': volume,
        'project_usage': inv.get('project_usage') or {'total_bytes': None, 'complete': False, 'parts': []},
        'temp_tars': temp_tar_summary,
        'images': {
            'kanjia_count': images.get('kanjia_count') if complete else None,
            'total_bytes': images.get('total_bytes') if complete else None,
            'current_tag': ((images.get('current_tag') or '').split(':', 1)[-1] or None),
            'current_id': images.get('current_id') or None,
            'rollback_tag': ((images.get('rollback_tag') or '').split(':', 1)[-1] or None),
            'rollback_id': images.get('rollback_id') or None,
            'rollback_known': rollback_known,
        },
        'backups': {
            'auto_sets': auto_sets,
            'restorable_sets': restorable_count,
            'minimum_restore_points': minimum_restore_points,
            'auto_max': AUTO_BACKUP_MAX,
            'max_age_days': AUTO_BACKUP_MAX_AGE_DAYS,
            'max_bytes': AUTO_BACKUP_MAX_BYTES,
            'total_bytes': total_bytes,
            'legacy_files': legacy_files,
            'legacy_bytes': legacy_bytes,
            'pinned': pinned,
            'valid_bytes': valid_bytes,
            'invalid_sets': invalid_count,
            'latest_valid_at_ms': latest_valid_at,
            'latest_valid_age_ms': latest_valid_age,
            'protected_sets': protected_sets,
            'protected_bytes': protected_bytes,
            'over_budget': over_budget,
            'over_budget_reason': over_reason,
            'restore_points': restore_points,
        },
        'last_cleanup': lc_out,
    }
    save_json_atomic(SUMMARY, summary)
    return summary


def _try_lock_fd(fd):
    try:
        if fcntl is not None:
            fcntl.flock(fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
            return True
        if msvcrt is not None:
            os.lseek(fd, 0, os.SEEK_SET)
            msvcrt.locking(fd, msvcrt.LK_NBLCK, 1)
            return True
    except OSError:
        return False
    return False


def _unlock_fd(fd):
    try:
        if fcntl is not None:
            try:
                fcntl.flock(fd, fcntl.LOCK_UN)
            except OSError:
                pass
        elif msvcrt is not None:
            try:
                os.lseek(fd, 0, os.SEEK_SET)
                msvcrt.locking(fd, msvcrt.LK_UNLCK, 1)
            except OSError:
                pass
    finally:
        try:
            os.close(fd)
        except OSError:
            pass


def lock_is_held():
    try:
        fd = os.open(LOCK, os.O_RDWR)
    except FileNotFoundError:
        return False
    except OSError:
        return True
    try:
        if _try_lock_fd(fd):
            _unlock_fd(fd)
            return False
        return True
    except Exception:  # noqa: BLE001
        try:
            os.close(fd)
        except OSError:
            pass
        return True


def lock_owner_info():
    try:
        with open(LOCK, encoding='utf-8') as f:
            m = json.load(f)
        return m if isinstance(m, dict) else None
    except Exception:  # noqa: BLE001
        return None


def take_lock():
    '''Acquire the housekeeping lock. Returns an open fd, or None when busy.
    The lock is a real OS lock on the open file descriptor, held for the
    whole command and released by close(). The lock file is never unlinked.'''
    os.makedirs(STATE, exist_ok=True)
    fd = os.open(LOCK, os.O_CREAT | os.O_RDWR, 0o600)
    if os.fstat(fd).st_size == 0:
        try:
            os.write(fd, chr(10).encode())
        except OSError:
            pass
    if not _try_lock_fd(fd):
        os.close(fd)
        return None
    try:
        node = os.uname().nodename if hasattr(os, 'uname') else 'unknown'
        os.lseek(fd, 0, os.SEEK_SET)
        os.ftruncate(fd, 0)
        os.write(fd, (json.dumps({'pid': os.getpid(), 'host': node, 'acquired_at_ms': now_ms()}) + chr(10)).encode('utf-8'))
        os.fsync(fd)
    except OSError:
        pass
    return fd


def release_lock(fd):
    if fd is not None:
        _unlock_fd(fd)


def cmd_inventory(args):
    inv = inventory()
    print(json.dumps(inv, ensure_ascii=False, indent=2, sort_keys=True))
    return 0 if inv.get('complete') else 10


def cmd_plan(args):
    inv = inventory()
    if not inv.get('complete'):
        print(json.dumps({'ok': False, 'error': 'inventory incomplete', 'errors': inv.get('errors')},
                         ensure_ascii=False, indent=2, sort_keys=True))
        return 10
    try:
        plan = build_plan(inv)
    except HkError as e:
        print(json.dumps({'ok': False, 'error': str(e)}, ensure_ascii=False, indent=2, sort_keys=True))
        return 10
    save_json_atomic(os.path.join(STATE, plan['plan_id'] + '.json'), plan, 0o600)
    save_json_atomic(os.path.join(STATE, 'last-plan.json'), plan, 0o600)
    out = {'ok': True, 'plan': plan, 'plan_id': plan['plan_id'], 'expires_at_ms': plan['expires_at_ms'],
           'totals': plan['totals'], 'over_budget': plan['over_budget'],
           'over_budget_reason': plan['over_budget_reason'],
           'protected_backups': plan['protected_backups'],
           'protected_backup_bytes': plan['protected_backup_bytes'],
           'protected_backup_detail': plan['protected_backup_detail'],
           'items': plan['items']}
    print(json.dumps(out, ensure_ascii=False, indent=2, sort_keys=True))
    return 0


def _plan_has(plan, kind, pred):
    for p in plan.get('items') or []:
        if p.get('kind') == kind and pred(p):
            return True
    return False


def validate_item(item, inv, plan):
    '''Re-validate one plan item against a fresh inventory and fresh plan.'''
    kind = item.get('kind')
    if kind == 'image':
        iid = canonical_image_id(item.get('id', ''))
        if not iid:
            return False, 'image id is not canonical'
        images = inv.get('images') or {}
        if not images.get('current_id') or not images.get('rollback_known'):
            return False, 'image protection set is not known'
        cur_id = canonical_image_id(images.get('current_id', ''))
        rb_id = canonical_image_id(images.get('rollback_id', ''))
        if same_image(iid, cur_id) or (rb_id and same_image(iid, rb_id)):
            return False, 'image is current or rollback'
        rows = [i for i in (images.get('list') or []) if same_image(i.get('id', ''), iid)]
        if len(rows) != 1:
            return False, 'image is not present exactly once'
        img = rows[0]
        if img.get('container_ref') or img.get('current') or img.get('rollback'):
            return False, 'image is referenced or protected'
        if not _plan_has(plan, 'image', lambda p: same_image(p.get('id', ''), iid)):
            return False, 'image is not eligible in the fresh plan'
        return True, ''
    if kind == 'backup_set':
        sid = item.get('id')
        if (not isinstance(sid, str) or not sid or sid in ('.', '..') or sid.startswith('.')
                or os.path.basename(sid) != sid):
            return False, 'invalid backup set id'
        rows = [s for s in ((inv.get('backups') or {}).get('sets') or []) if s.get('id') == sid]
        if len(rows) != 1:
            return False, 'backup set is not present'
        s = rows[0]
        if not s.get('valid'):
            return False, 'backup set is invalid'
        if s.get('pinned'):
            return False, 'backup set is pinned'
        if item.get('created_at_ms') != s.get('created_at_ms'):
            return False, 'backup set identity changed (created_at)'
        if item.get('bytes') != s.get('bytes'):
            return False, 'backup set identity changed (bytes)'
        if item.get('db_sha256') and item.get('db_sha256') != s.get('db_sha256'):
            return False, 'backup set identity changed (db_sha256)'
        if item.get('image_id') and not same_image(item.get('image_id'), s.get('image_id', '')):
            return False, 'backup set identity changed (image)'
        protected, _cands, _kept, _over, _reason = backup_protection(inv)
        if sid in protected:
            return False, 'backup set became protected'
        if not _plan_has(plan, 'backup_set', lambda p: p.get('id') == sid):
            return False, 'backup set is not eligible in the fresh plan'
        return True, ''
    if kind == 'temp_tar':
        p = item.get('id')
        if not isinstance(p, str) or os.path.dirname(p) != '/tmp' or os.path.basename(p) != p:
            return False, 'path is outside the temp tar allowlist'
        name = os.path.basename(p)
        if not (name.startswith('kanjia-image-') and name.endswith('.tar')):
            return False, 'path is outside the temp tar allowlist'
        try:
            st = os.lstat(p)
        except OSError:
            return False, 'temp tar is gone'
        if stat.S_ISLNK(st.st_mode) or not stat.S_ISREG(st.st_mode):
            return False, 'temp tar is not a regular file'
        if st.st_size != item.get('bytes'):
            return False, 'temp tar identity changed (size)'
        if int(st.st_mtime * 1000) != item.get('mtime_ms'):
            return False, 'temp tar identity changed (mtime)'
        if now_ms() - int(st.st_mtime * 1000) < TAR_MIN_AGE_S * 1000:
            return False, 'temp tar is younger than the minimum age'
        cur_tag = ((inv.get('images') or {}).get('current_tag') or '').split(':')[-1]
        if name == 'kanjia-image-%s.tar' % cur_tag:
            return False, 'temp tar belongs to the current image'
        if not _plan_has(plan, 'temp_tar', lambda x: x.get('id') == p):
            return False, 'temp tar is not eligible in the fresh plan'
        return True, ''
    return False, 'unknown item kind'


def _load_plan(plan_id):
    if not isinstance(plan_id, str) or not plan_id or os.path.basename(plan_id) != plan_id:
        raise HkError('invalid plan id')
    plan = load_json(os.path.join(STATE, plan_id + '.json'), None)
    if not isinstance(plan, dict):
        raise HkError('plan not found')
    if plan.get('schema_version') != SCHEMA_VERSION or plan.get('root') != ROOT:
        raise HkError('plan schema or root mismatch')
    created = plan.get('created_at_ms')
    expires = plan.get('expires_at_ms')
    if not isinstance(created, int) or not isinstance(expires, int):
        raise HkError('plan timestamps missing')
    if expires - created != PLAN_TTL_MS:
        raise HkError('plan ttl is not the expected value')
    if plan.get('plan_id') != plan_id:
        raise HkError('plan id mismatch')
    return plan


def cmd_apply(args):
    fd = take_lock()
    if fd is None:
        print(json.dumps({'ok': False, 'error': 'housekeeping lock is held by another process',
                          'lock_owner': lock_owner_info()}, ensure_ascii=False, indent=2, sort_keys=True))
        return 3
    try:
        try:
            plan = _load_plan(args.plan_id)
        except HkError as e:
            print(json.dumps({'ok': False, 'error': str(e)}, ensure_ascii=False, indent=2, sort_keys=True))
            return 4
        now = now_ms()
        if now > plan['expires_at_ms'] or now - plan['created_at_ms'] > PLAN_TTL_MS:
            print(json.dumps({'ok': False, 'error': 'plan expired', 'plan_id': plan['plan_id']},
                             ensure_ascii=False, indent=2, sort_keys=True))
            return 5
        try:
            inv0 = inventory()
            fresh0 = build_plan(inv0)
        except HkError as e:
            print(json.dumps({'ok': False, 'error': 'fresh inventory failed: %s' % e},
                             ensure_ascii=False, indent=2, sort_keys=True))
            return 9
        if (fresh0['current_image'] != plan.get('current_image')
                or fresh0['rollback_image'] != plan.get('rollback_image')
                or fresh0['rollback_known'] != plan.get('rollback_known')):
            print(json.dumps({'ok': False, 'error': 'current/rollback image changed since the plan was built'},
                             ensure_ascii=False, indent=2, sort_keys=True))
            return 6
        results = []
        removed_logical = 0
        counts = {'images': 0, 'backups': 0, 'tars': 0}
        refused = False
        for item in plan.get('items') or []:
            now = now_ms()
            if now > plan['expires_at_ms'] or now - plan['created_at_ms'] > PLAN_TTL_MS:
                results.append({'kind': item.get('kind'), 'id': item.get('id'), 'ok': False,
                                'reason': 'plan expired during apply'})
                refused = True
                break
            try:
                inv = inventory()
                fresh = build_plan(inv)
            except HkError as e:
                results.append({'kind': item.get('kind'), 'id': item.get('id'), 'ok': False,
                                'reason': 'fresh inventory failed: %s' % e})
                refused = True
                break
            if (fresh['current_image'] != plan.get('current_image')
                    or fresh['rollback_image'] != plan.get('rollback_image')
                    or fresh['rollback_known'] != plan.get('rollback_known')):
                results.append({'kind': item.get('kind'), 'id': item.get('id'), 'ok': False,
                                'reason': 'current/rollback image changed during apply'})
                refused = True
                break
            ok, why = validate_item(item, inv, fresh)
            if not ok:
                results.append({'kind': item.get('kind'), 'id': item.get('id'), 'ok': False, 'reason': why})
                continue
            try:
                if item['kind'] == 'image':
                    rc, out, err = run(['docker', 'rmi', item['id']], 120)
                    if rc != 0:
                        raise HkError('docker rmi failed: %s' % (err or out).strip()[:200])
                    removed_logical += int(item.get('bytes') or 0)
                    counts['images'] += 1
                elif item['kind'] == 'backup_set':
                    d = os.path.join(AUTOBACK, item['id'])
                    if os.path.islink(d) or not os.path.isdir(d):
                        raise HkError('backup set path is not a real directory')
                    if os.path.dirname(os.path.realpath(d)) != os.path.realpath(AUTOBACK):
                        raise HkError('backup set path escapes the auto backup directory')
                    valid, reason, m = _verify_backup_set(d, item['id'])
                    if not valid:
                        raise HkError('backup set verification failed: %s' % reason)
                    if m.get('created_at_ms') != item.get('created_at_ms') or m.get('db_sha256') != item.get('db_sha256'):
                        raise HkError('backup set identity changed')
                    b, okb = dir_size(d)
                    if not okb:
                        raise HkError('backup set size is unknown')
                    shutil.rmtree(d)
                    removed_logical += b
                    counts['backups'] += 1
                elif item['kind'] == 'temp_tar':
                    p = item['id']
                    st = os.lstat(p)
                    if stat.S_ISLNK(st.st_mode) or not stat.S_ISREG(st.st_mode):
                        raise HkError('temp tar is not a regular file')
                    if st.st_size != item.get('bytes') or int(st.st_mtime * 1000) != item.get('mtime_ms'):
                        raise HkError('temp tar identity changed')
                    os.unlink(p)
                    removed_logical += st.st_size
                    counts['tars'] += 1
                else:
                    raise HkError('unknown item kind')
                results.append({'kind': item['kind'], 'id': item['id'], 'ok': True,
                                'bytes': item.get('bytes') or 0})
            except (HkError, OSError) as e:
                results.append({'kind': item['kind'], 'id': item['id'], 'ok': False, 'reason': str(e)[:300]})
        all_ok = all(r.get('ok') for r in results) and not refused
        try:
            after = inventory()
        except Exception as e:  # noqa: BLE001
            after = {'complete': False, 'errors': ['post-apply inventory: %s' % e]}
        last_cleanup = {
            'at_ms': now_ms(),
            'result': 'ok' if all_ok else 'partial',
            # Logical size of the removed items only. Physical reclaim needs a
            # same-volume exclusive measurement this tool does not perform.
            'freed_bytes': None,
            'removed_item_logical_bytes': removed_logical,
            'actual_physical_reclaim_bytes': None,
            'actual_freed_bytes': None,
            'planned_bytes': int((plan.get('totals') or {}).get('bytes') or 0),
            'removed_images': counts['images'],
            'removed_backups': counts['backups'],
            'removed_tars': counts['tars'],
        }
        summary = None
        summary_error = None
        try:
            summary = write_summary(after, last_cleanup, plan)
        except Exception as e:  # noqa: BLE001
            summary_error = str(e)[:200]
            results.append({'kind': 'summary', 'id': '', 'ok': False, 'reason': summary_error})
        applied_at = now_ms()
        record = {'schema_version': SCHEMA_VERSION, 'plan_id': plan['plan_id'],
                  'applied_at_ms': applied_at, 'results': results,
                  'last_cleanup': last_cleanup, 'before': inv0.get('generated_at_ms')}
        record_saved = True
        try:
            save_json_atomic(os.path.join(STATE, 'last-apply.json'), record, 0o600)
        except OSError as e:
            record_saved = False
            results.append({'kind': 'apply-record', 'id': '', 'ok': False, 'reason': str(e)[:200]})
        all_ok = all_ok and summary_error is None and record_saved
        out = {'ok': all_ok, 'schema_version': SCHEMA_VERSION, 'plan_id': plan['plan_id'],
               'applied_at_ms': applied_at, 'before': inv0.get('generated_at_ms'),
               'freed_bytes': None,
               'removed_item_logical_bytes': removed_logical,
               'actual_physical_reclaim_bytes': None,
               'actual_freed_bytes': None,
               'space_accounting_basis': SPACE_ACCOUNTING_BASIS,
               'planned_bytes': last_cleanup['planned_bytes'],
               'results': results, 'last_cleanup': last_cleanup,
               'summary_status': summary.get('status') if isinstance(summary, dict) else None}
        print(json.dumps(out, ensure_ascii=False, indent=2, sort_keys=True))
        return 0 if all_ok else 7
    finally:
        release_lock(fd)


def _read_text_file(path, limit=4096):
    try:
        st = os.lstat(path)
    except OSError:
        return ''
    if stat.S_ISLNK(st.st_mode) or not stat.S_ISREG(st.st_mode) or st.st_size > limit:
        return ''
    try:
        with open(path, encoding='utf-8', errors='replace') as f:
            return f.read().strip()
    except OSError:
        return ''


def _deploy_version(tag):
    v = os.environ.get('KANJIA_VERSION', '').strip()
    if v:
        return v
    v = _read_text_file(os.path.join(ROOT, 'VERSION'))
    if v:
        return v
    return tag.split(':')[-1] if ':' in tag else tag


def _deploy_commit():
    for name in ('COMMIT', '.commit', 'commit.txt'):
        c = _read_text_file(os.path.join(ROOT, name))
        if c:
            return c
    return ''


def _record_backup_attempt(result, backup_id=None, error=None):
    st = load_backup_state()
    now = now_ms()
    st.update({'schema_version': 1, 'last_attempt_ms': now, 'last_result': result,
               'interval_hours': BACKUP_INTERVAL_HOURS})
    if result == 'ok':
        st['last_success_ms'] = now
        st['last_backup_id'] = backup_id
        st['last_error'] = None
    elif result == 'skipped':
        st['last_error'] = None
    else:
        st['last_error'] = (error or 'backup failed')[:300]
    try:
        save_json_atomic(BACKUP_STATE, st, 0o600)
    except OSError:
        pass


def _create_auto_set(cur, img):
    now = now_ms()
    tag = cur.get('tag') or ''
    ts = dt.datetime.now().strftime('%Y%m%d-%H%M%S')
    safe_tag = ''.join(c if (c.isalnum() or c in '._-') else '_' for c in (tag.split(':')[-1] or 'unknown'))
    base = 'bk-%s-%s' % (ts, safe_tag[:40])
    bid = base
    n = 1
    while os.path.lexists(os.path.join(AUTOBACK, bid)):
        n += 1
        bid = '%s-%d' % (base, n)
    d = os.path.join(AUTOBACK, bid)
    os.makedirs(AUTOBACK, exist_ok=True)
    tmpd = tempfile.mkdtemp(prefix='.tmp-', dir=AUTOBACK)
    os.chmod(tmpd, 0o700)
    try:
        dbcopy = os.path.join(tmpd, 'kanjia.db')
        # SQLite online backup API: reads a consistent snapshot even when the
        # live database is in WAL mode. Never copy a live database file.
        src = sqlite3.connect(_sqlite_uri(DB, 'mode=ro'), uri=True, timeout=30)
        try:
            dst = sqlite3.connect(dbcopy)
            try:
                src.backup(dst)
            finally:
                dst.close()
        finally:
            src.close()
        for ext in ('-wal', '-shm'):
            p = dbcopy + ext
            if os.path.lexists(p):
                st = os.lstat(p)
                if stat.S_ISLNK(st.st_mode) or not stat.S_ISREG(st.st_mode):
                    raise HkError('bad sqlite sidecar after backup')
                if st.st_size > 0:
                    raise HkError('non-empty sqlite sidecar after backup')
                os.unlink(p)
        os.chmod(dbcopy, 0o600)
        chk = sqlite3.connect(_sqlite_uri(dbcopy, 'mode=ro&immutable=1'), uri=True, timeout=20)
        try:
            row = chk.execute('PRAGMA integrity_check').fetchone()
            if not row or row[0] != 'ok':
                raise HkError('backup integrity_check failed')
            chk.execute('SELECT count(*) FROM sqlite_master').fetchone()
        finally:
            chk.close()
        if not _is_regular_file(CONFIG) or os.path.getsize(CONFIG) <= 0:
            raise HkError('config missing or empty')
        with open(CONFIG, 'rb') as f:
            cfg_bytes = f.read()
        if not _config_looks_valid(cfg_bytes):
            raise HkError('config does not parse')
        cfgcopy = os.path.join(tmpd, 'config.yaml')
        with open(cfgcopy, 'wb') as f:
            f.write(cfg_bytes)
        os.chmod(cfgcopy, 0o600)
        compose_sha = None
        for cand in (os.path.join(ROOT, 'docker-compose.yml'), os.path.join(ROOT, 'compose', 'docker-compose.yml')):
            if _is_regular_file(cand, 4 << 20):
                with open(cand, 'rb') as f:
                    comp_bytes = f.read()
                comp_path = os.path.join(tmpd, 'docker-compose.yml')
                with open(comp_path, 'wb') as f:
                    f.write(comp_bytes)
                os.chmod(comp_path, 0o600)
                compose_sha = sha256_bytes(comp_bytes)
                break
        version = _deploy_version(tag)
        commit = _deploy_commit()
        state = read_deploy_state()
        dep = {
            'schema_version': 1, 'backup_id': bid, 'created_at_ms': now, 'tag': tag,
            'image_id': img, 'version': version, 'commit': commit,
            'compose_sha256': compose_sha,
            'deploy_state': ({'current': state.get('current'), 'rollback': state.get('rollback')} if state else None),
        }
        dep_path = os.path.join(tmpd, 'deployment.json')
        with open(dep_path, 'w', encoding='utf-8') as f:
            json.dump(dep, f, ensure_ascii=False, indent=2, sort_keys=True)
            f.write(chr(10))
            f.flush()
            os.fsync(f.fileno())
        os.chmod(dep_path, 0o600)
        for name in os.listdir(tmpd):
            p = os.path.join(tmpd, name)
            if not _is_regular_file(p):
                raise HkError('temporary backup set contains a non-regular entry')
            _fsync_file(p)
        _fsync_dir(tmpd)
        manifest = {
            'schema_version': 1, 'backup_id': bid, 'created_at_ms': now, 'tag': tag,
            'image_id': img, 'version': version, 'commit': commit,
            'db_sha256': sha256_file(dbcopy), 'db_bytes': os.path.getsize(dbcopy),
            'config_sha256': sha256_file(cfgcopy),
            'deployment_sha256': sha256_file(dep_path),
            'compose_sha256': compose_sha,
            'integrity_check': 'ok', 'auto': True, 'pinned': False,
            'restore': ('stop kanjia; copy kanjia.db over data/kanjia.db and remove kanjia.db-wal/shm; '
                        'restore config.yaml; docker compose up -d --no-build with the matching image tag'),
        }
        save_json_atomic(os.path.join(tmpd, 'manifest.json'), manifest, 0o600)
        _fsync_dir(tmpd)
        os.chmod(tmpd, 0o700)
        os.rename(tmpd, d)
        _fsync_dir(AUTOBACK)
        valid, reason, _m = _verify_backup_set(d, bid)
        if not valid:
            shutil.rmtree(d, ignore_errors=True)
            raise HkError('backup verification failed: ' + reason)
        return bid, manifest
    except Exception as e:  # noqa: BLE001
        shutil.rmtree(tmpd, ignore_errors=True)
        if isinstance(e, HkError):
            raise
        raise HkError('backup set creation failed: %s' % e)


def _backup_max_age_ms(args):
    v = getattr(args, 'max_age_ms', None)
    if v is None:
        return AUTO_BACKUP_MAX_AGE_MS
    try:
        v = int(v)
    except (TypeError, ValueError):
        raise HkError('max_age_ms must be an integer')
    if v < 0:
        raise HkError('max_age_ms must be >= 0')
    return v


def _backup_readiness_ctx(img):
    # The running image is present by definition; extra local ids are a bonus.
    ids = [img] if img else []
    try:
        for i in docker_images():
            if not any(same_image(i['id'], x) for x in ids):
                ids.append(i['id'])
    except HkError:
        pass
    return {'image_ids': ids, 'live_schema': _live_schema_version(),
            'live_config_sha': _current_config_sha()}


def cmd_backup(args):
    fd = take_lock()
    if fd is None:
        print(json.dumps({'ok': False, 'error': 'housekeeping lock is held by another process',
                          'lock_owner': lock_owner_info()}, ensure_ascii=False, indent=2, sort_keys=True))
        return 3
    try:
        try:
            cur = container_image()
        except HkError as e:
            _record_backup_attempt('error', error=str(e))
            print(json.dumps({'ok': False, 'error': str(e)}, ensure_ascii=False, indent=2, sort_keys=True))
            return 4
        img = canonical_image_id(cur.get('image', ''))
        if not img:
            _record_backup_attempt('error', error='running image id is not canonical')
            print(json.dumps({'ok': False, 'error': 'running image id is not canonical'},
                             ensure_ascii=False, indent=2, sort_keys=True))
            return 4
        now = now_ms()
        try:
            max_age_ms = _backup_max_age_ms(args)
        except HkError as e:
            print(json.dumps({'ok': False, 'error': str(e)}, ensure_ascii=False, indent=2, sort_keys=True))
            return 2
        for s in backup_sets(_backup_readiness_ctx(img)):
            if not s.get('valid') or not s.get('restore_ready'):
                continue
            if not same_image(s.get('image_id', ''), img):
                continue
            if s.get('schema_match') is not True or s.get('config_match') is not True:
                continue
            age_ms = now - int(s.get('created_at_ms') or 0)
            if age_ms <= max_age_ms:
                _record_backup_attempt('skipped')
                print(json.dumps({'ok': True, 'skipped': True, 'code': 'BACKUP_FRESH',
                                  'reason': 'a verified backup set within max age already exists for this image',
                                  'set': s['id'], 'age_ms': age_ms, 'max_age_ms': max_age_ms,
                                  'fresh': True, 'restore_ready': True, 'verified': True,
                                  'image_compatible': True, 'schema_match': True,
                                  'config_match': True}, ensure_ascii=False, indent=2, sort_keys=True))
                return 0
        if not _is_regular_file(DB) or os.path.getsize(DB) <= 0:
            _record_backup_attempt('error', error='database missing or empty')
            print(json.dumps({'ok': False, 'error': 'database missing or empty'},
                             ensure_ascii=False, indent=2, sort_keys=True))
            return 5
        try:
            bid, manifest = _create_auto_set(cur, img)
        except (HkError, OSError) as e:
            _record_backup_attempt('error', error=str(e))
            print(json.dumps({'ok': False, 'error': str(e)[:300]}, ensure_ascii=False, indent=2, sort_keys=True))
            return 6
        _record_backup_attempt('ok', backup_id=bid)
        schema_v = _db_schema_version(os.path.join(AUTOBACK, bid, 'kanjia.db'), immutable=True)
        live_schema = _live_schema_version()
        live_cfg = _current_config_sha()
        print(json.dumps({'ok': True, 'backup_id': bid, 'image_id': img, 'tag': cur.get('tag'),
                          'db_sha256': manifest['db_sha256'], 'db_bytes': manifest['db_bytes'],
                          'config_sha256': manifest['config_sha256'],
                          'created_at_ms': manifest.get('created_at_ms'),
                          'age_ms': max(0, now_ms() - int(manifest.get('created_at_ms') or 0)),
                          'max_age_ms': max_age_ms, 'code': 'BACKUP_CREATED',
                          'fresh': True, 'restore_ready': True, 'verified': True,
                          'image_compatible': True, 'schema_version': schema_v,
                          'schema_match': ((schema_v == live_schema)
                                           if (schema_v is not None and live_schema is not None) else None),
                          'config_match': ((manifest['config_sha256'] == live_cfg) if live_cfg else None)},
                         ensure_ascii=False, indent=2, sort_keys=True))
        return 0
    finally:
        release_lock(fd)


def cmd_backup_check(args):
    '''Read-only pre-deploy check: is a fresh, restorable backup available?'''
    try:
        max_age_ms = _backup_max_age_ms(args)
    except HkError as e:
        print(json.dumps({'ok': False, 'code': 'BAD_ARGUMENT', 'error': str(e)},
                         ensure_ascii=False, indent=2, sort_keys=True))
        return 2
    inv = inventory()
    complete = bool(inv.get('complete'))
    images = inv.get('images') or {}
    cur_id = images.get('current_id') or ''
    sets = (inv.get('backups') or {}).get('sets') or []
    candidates = []
    rejected = []
    for s in sets:
        if not s.get('valid'):
            continue
        if not same_image(s.get('image_id', ''), cur_id):
            continue
        if not s.get('restore_ready'):
            rejected.append({'id': s.get('id'), 'reasons': s.get('reasons') or []})
            continue
        age_ms = _int_or_none(s.get('age_ms'))
        if age_ms is None:
            age_ms = now_ms() - int(s.get('created_at_ms') or 0)
        candidates.append({'id': s.get('id'), 'age_ms': age_ms, 'image_id': s.get('image_id'),
                           'schema_match': s.get('schema_match'), 'config_match': s.get('config_match'),
                           'restore_ready': True})
    candidates.sort(key=lambda c: (c['age_ms'], str(c['id'] or '')))
    best = candidates[0] if candidates else None
    code = 'OK'
    reason = None
    if not complete or not cur_id:
        code = 'PRE_BACKUP_UNVERIFIED'
        reason = 'inventory incomplete or current image unknown'
    elif best is None:
        code = 'PRE_BACKUP_MISSING'
        reason = 'no verified, restorable backup set for the running image'
    elif best['schema_match'] is not True:
        code = 'PRE_BACKUP_SCHEMA_UNKNOWN' if best['schema_match'] is None else 'PRE_BACKUP_SCHEMA_MISMATCH'
        reason = 'backup schema revision does not match the live database'
    elif best['config_match'] is not True:
        code = 'PRE_BACKUP_CONFIG_UNKNOWN' if best['config_match'] is None else 'PRE_BACKUP_CONFIG_CHANGED'
        reason = 'backup config does not match the live config'
    elif best['age_ms'] > max_age_ms:
        code = 'PRE_BACKUP_STALE'
        reason = 'newest restorable backup is older than the pre-deploy window'
    ok = code == 'OK'
    print(json.dumps({'ok': ok, 'fresh': ok, 'code': code, 'reason': reason,
                      'set': best['id'] if best else None,
                      'age_ms': best['age_ms'] if best else None, 'max_age_ms': max_age_ms,
                      'restore_ready': bool(best), 'image_compatible': True if best else None,
                      'schema_match': best['schema_match'] if best else None,
                      'config_match': best['config_match'] if best else None,
                      'inventory_complete': complete, 'current_id': cur_id or None,
                      'candidates': candidates[:8], 'rejected': rejected[:8]},
                     ensure_ascii=False, indent=2, sort_keys=True))
    return 0 if ok else 12


def cmd_record_deploy(args):
    fd = take_lock()
    if fd is None:
        print(json.dumps({'ok': False, 'error': 'housekeeping lock is held by another process',
                          'lock_owner': lock_owner_info()}, ensure_ascii=False, indent=2, sort_keys=True))
        return 3
    try:
        try:
            cur = container_image()
            cur_id = canonical_image_id(cur.get('image', ''))
            if not cur_id:
                raise HkError('running container image id is not canonical')
            want = resolve_image_id(args.current_id)
            if not want:
                raise HkError('current image id is not a full or unique short image id')
            if not same_image(want, cur_id):
                raise HkError('current image id does not match the running container')
            rb = resolve_image_id(args.rollback_id)
            if not rb:
                raise HkError('rollback image id is not a full or unique short image id')
            if same_image(rb, cur_id):
                raise HkError('rollback image equals the running image')
            state = {
                'schema_version': 1,
                'recorded_at_ms': now_ms(),
                'current': {'id': cur_id, 'tag': cur.get('tag') or ''},
                'rollback': {'id': rb, 'tag': args.rollback_tag or ''},
            }
            save_json_atomic(DEPLOY_STATE, state, 0o600)
        except HkError as e:
            print(json.dumps({'ok': False, 'error': str(e)}, ensure_ascii=False, indent=2, sort_keys=True))
            return 11
        print(json.dumps({'ok': True, 'current': cur_id, 'rollback': rb,
                          'rollback_tag': args.rollback_tag or ''},
                         ensure_ascii=False, indent=2, sort_keys=True))
        return 0
    finally:
        release_lock(fd)


def cmd_verify(args):
    inv = inventory()
    plan = None
    plan_error = None
    try:
        plan = build_plan(inv)
    except HkError as e:
        plan_error = str(e)
    prev = load_json(SUMMARY, {})
    lc = prev.get('last_cleanup') if isinstance(prev, dict) else {}
    last = load_json(os.path.join(STATE, 'last-apply.json'), {})
    if not lc and isinstance(last, dict):
        lc = last.get('last_cleanup') or {}
    summary = write_summary(inv, lc if isinstance(lc, dict) else {}, plan)
    sets = (inv.get('backups') or {}).get('sets') or []
    valid = [s for s in sets if s.get('valid')]
    invalid = [s for s in sets if not s.get('valid')]
    restorable = [s for s in sets if s.get('restore_ready') is True]
    verdicts = {
        'inventory_complete': bool(inv.get('complete')),
        'current_image': bool((inv.get('images') or {}).get('current_id')),
        'rollback_known': bool((inv.get('images') or {}).get('rollback_known')),
        'auto_sets_valid': len(valid),
        'auto_sets_invalid': len(invalid),
        'restorable_sets': len(restorable),
        'legacy_files': len((inv.get('backups') or {}).get('legacy') or []),
        'minimum_restore_points': len(restorable) >= 2,
        'over_budget': (plan or {}).get('over_budget') if isinstance(plan, dict) else None,
        'protected_backup_bytes': (plan or {}).get('protected_backup_bytes') if isinstance(plan, dict) else None,
        'plan_buildable': plan is not None,
        'plan_error': plan_error,
        'errors': inv.get('errors') or [],
    }
    ok = (verdicts['inventory_complete'] and verdicts['current_image'] and verdicts['rollback_known']
          and verdicts['auto_sets_invalid'] == 0 and verdicts['minimum_restore_points']
          and plan is not None and not verdicts['over_budget'])
    print(json.dumps({'ok': bool(ok), 'verdicts': verdicts, 'summary': summary},
                     ensure_ascii=False, indent=2, sort_keys=True))
    return 0 if ok else 8


def cmd_status(args):
    inv = inventory()
    plan = None
    try:
        plan = build_plan(inv)
    except HkError:
        plan = None
    prev = load_json(SUMMARY, {})
    lc = prev.get('last_cleanup') if isinstance(prev, dict) else {}
    last = load_json(os.path.join(STATE, 'last-apply.json'), {})
    if not lc and isinstance(last, dict):
        lc = last.get('last_cleanup') or {}
    summary = write_summary(inv, lc if isinstance(lc, dict) else {}, plan)
    print(json.dumps({'ok': summary.get('status') == 'ok', 'summary': summary},
                     ensure_ascii=False, indent=2, sort_keys=True))
    return 0


def main(argv=None):
    p = argparse.ArgumentParser(description='Kanjia bounded production housekeeping')
    sub = p.add_subparsers(dest='cmd', required=True)
    sub.add_parser('inventory')
    sub.add_parser('plan')
    a = sub.add_parser('apply')
    a.add_argument('plan_id')
    sub.add_parser('verify')
    b = sub.add_parser('backup')
    b.add_argument('--max-age-ms', type=int, default=None)
    bc = sub.add_parser('backup-check')
    bc.add_argument('--max-age-ms', type=int, default=None)
    r = sub.add_parser('record-deploy')
    r.add_argument('--current-id', required=True)
    r.add_argument('--rollback-id', required=True)
    r.add_argument('--rollback-tag', default='')
    sub.add_parser('status')
    args = p.parse_args(argv)
    fn = {'inventory': cmd_inventory, 'plan': cmd_plan, 'apply': cmd_apply, 'verify': cmd_verify,
          'backup': cmd_backup, 'backup-check': cmd_backup_check,
          'record-deploy': cmd_record_deploy, 'status': cmd_status}[args.cmd]
    return fn(args)


if __name__ == '__main__':
    sys.exit(main())
