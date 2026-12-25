# -*- coding: utf-8 -*-
"""Tests for scripts/redact_evidence.py (Round 69, KJ-R69-005)."""
import json
import os
import sys
import tempfile
import unittest
import zipfile

HERE = os.path.dirname(os.path.abspath(__file__))
if HERE not in sys.path:
    sys.path.insert(0, HERE)

import redact_evidence as R  # noqa: E402

TOKEN = 'AbCd' + 'EfGh' + 'IjKl' + 'MnOp' + 'QrStUvWxYz' + '0123456789'
IP = '192.' + '168.50.20'
LENS = '4f83d53103567a43#1'
CAM = '0123456789abcdef'


class ScrubTextTest(unittest.TestCase):
    def assertClean(self, text):
        self.assertEqual({}, R.leaks(text), text)

    def test_media_token_is_redacted_and_endpoint_shape_kept(self):
        s = 'src="http://' + IP + ':8600/media/1234?t=' + TOKEN + '"'
        out = R.scrub_text(s)
        self.assertIn('http://HOST/media/1234?t=REDACTED', out)
        self.assertNotIn(TOKEN, out)
        self.assertNotIn(IP, out)
        self.assertClean(out)

    def test_short_query_token_is_redacted_too(self):
        out = R.scrub_text('/api/events/1/thumb?t=abc123')
        self.assertIn('?t=REDACTED', out)
        self.assertNotIn('abc123', out)

    def test_epoch_cursor_t_is_kept(self):
        out = R.scrub_text('#/playback?lens=x&day=2026-12-25&t=1798160872376')
        self.assertIn('t=1798160872376', out)

    def test_other_query_credentials(self):
        for key in ('token', 'access_token', 'key', 'sig', 'password', 'session'):
            out = R.scrub_text('/x?' + key + '=' + TOKEN)
            self.assertIn(key + '=REDACTED', out)
            self.assertNotIn(TOKEN, out)

    def test_headers(self):
        s = 'Authorization: Bearer ' + TOKEN + '\nCookie: kanjia_token=' + TOKEN
        out = R.scrub_text(s)
        self.assertIn('Authorization: Bearer REDACTED', out)
        self.assertIn('Cookie: REDACTED', out)
        self.assertNotIn(TOKEN, out)

    def test_url_credentials_and_host(self):
        out = R.scrub_text('rtsp://admin:hunter2@camera.local:554/stream')
        self.assertNotIn('admin', out)
        self.assertNotIn('hunter2', out)
        self.assertNotIn('camera.local', out)
        self.assertTrue(out.startswith('rtsp://HOST'))

    def test_paths_ids_mac(self):
        s = ('/vol5/1000/kanjia/data/recordings/a.mp4 /home/nick/x ' + LENS + ' '
             + CAM + ' 00:1A:2B:3C:4D:5E')
        out = R.scrub_text(s)
        self.assertIn('/DATA/...', out)
        self.assertIn('/HOME/...', out)
        self.assertIn('lens-x', out)
        self.assertIn('camera-x', out)
        self.assertIn('MAC', out)
        self.assertClean(out)

    def test_request_id_and_digest_stay_readable(self):
        s = 'rid=1b3a01f6ebc881ae sha256:3622661e39f82c7d camera 4f83d53103567a43'
        out = R.scrub_text(s)
        self.assertIn('rid=1b3a01f6ebc881ae', out)
        self.assertIn('sha256:3622661e39f82c7d', out)
        self.assertIn('camera-x', out)
        self.assertEqual({}, R.leaks(out))

    def test_env_and_sshpass(self):
        out = R.scrub_text('KANJIA_SSH_PASS=' + TOKEN + ' ssh' + 'pass -p ' + TOKEN)
        self.assertIn('KANJIA_SSH_PASS=REDACTED', out)
        self.assertIn('ssh' + 'pass -p REDACTED', out)
        self.assertNotIn(TOKEN, out)

    def test_explicit_secret_list(self):
        s = 'detail: the box answered with hunter2 on port 22'
        out = R.scrub_text(s, secrets=['hunter2'])
        self.assertNotIn('hunter2', out)
        self.assertIn('REDACTED', out)

    def test_idempotent(self):
        s = 'http://' + IP + '/media/9?t=' + TOKEN
        once = R.scrub_text(s)
        self.assertEqual(once, R.scrub_text(once))


class ScrubObjectTest(unittest.TestCase):
    def test_nested_json_and_keys(self):
        obj = {
            'screens': [{'route': '#/playback?lens=' + LENS + '&t=1798160872376'}],
            'media': {'src': 'http://' + IP + '/media/1?t=' + TOKEN},
            'stderr': 'fatal: ' + '/vol5/1000/x' + ' from ' + IP,
            'note': 'Cookie: a=' + TOKEN,
        }
        out = R.scrub(obj)
        blob = json.dumps(out, ensure_ascii=False)
        self.assertNotIn(TOKEN, blob)
        self.assertNotIn(IP, blob)
        self.assertNotIn(LENS, blob)
        self.assertIn('t=1798160872376', blob)
        self.assertEqual({}, R.leaks(blob))

    def test_json_bytes_roundtrip(self):
        raw = json.dumps({'src': 'http://' + IP + '/media/1?t=' + TOKEN}).encode('utf-8')
        out = R.scrub_json_bytes(raw)
        self.assertEqual({}, R.leaks(out.decode('utf-8')))
        self.assertIn('REDACTED', out.decode('utf-8'))


class ZipAndCliTest(unittest.TestCase):
    def test_scrub_zip_rewrites_text_entries_only(self):
        with tempfile.TemporaryDirectory() as td:
            src = os.path.join(td, 'in.zip')
            dst = os.path.join(td, 'out.zip')
            png = b'\x89PNG\r\n\x1a\n' + bytes(range(32)) + TOKEN.encode('ascii')
            with zipfile.ZipFile(src, 'w') as z:
                z.writestr('evidence/x.json', json.dumps({'src': 'http://' + IP + '/media/1?t=' + TOKEN}))
                z.writestr('shots/a.png', png)
            entries, found = R.scrub_zip(src, dst)
            self.assertEqual(2, entries)
            self.assertTrue(found.get('media-token', 0) >= 1)
            with zipfile.ZipFile(dst) as z:
                txt = z.read('evidence/x.json').decode('utf-8')
                self.assertEqual({}, R.leaks(txt))
                self.assertEqual(png, z.read('shots/a.png'))

    def test_check_path_reports_leaks(self):
        with tempfile.TemporaryDirectory() as td:
            p = os.path.join(td, 'a.json')
            with open(p, 'w', encoding='utf-8') as fh:
                fh.write(json.dumps({'src': 'http://' + IP + '/media/1?t=' + TOKEN}))
            self.assertTrue(R.check_path(p))
            self.assertEqual(1, R.main(['check', p]))
            self.assertEqual(0, R.main(['scrub', p]))
            self.assertEqual({}, R.check_path(p))


if __name__ == '__main__':
    unittest.main()
