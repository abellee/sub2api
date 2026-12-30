"""Local upload client tests. No network or R2 account required."""
import contextlib
import hashlib
import io
import json
import tempfile
import threading
import unittest
from pathlib import Path
from unittest.mock import patch

import r2_client as client


class UploadTest(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.files = []
        for i in range(3):
            image = Path(tmp.name) / ('private-%d.png' % i)
            image.write_bytes(b'\x89PNG\r\n\x1a\n' + bytes([i]))
            self.files.append(image)
        self.output = io.StringIO()
        self.base = 'https://example.test/reference'

    def test_one_approval_parallel_partial_failure(self):
        barrier = threading.Barrier(3, timeout=5)
        calls = []
        proofs = {}
        pending = iter([TimeoutError(), None, {}])

        def control(host, proof, action, payload=None):
            calls.append((action, proof))
            if action == 'ready':
                result = next(pending)
                if isinstance(result, Exception):
                    raise result
                return result
            if action == 'begin':
                self.assertEqual(payload, {'size': 9, 'mime_type': 'image/png'})
                return {'proof': proof}
            if action == 'finish':
                return {'asset_id': 'asset-%d' % proofs[proof]}

        def transfer(source, ticket, size, prefix):
            index = source.read()[-1] + 1
            proofs[ticket['proof']] = index
            barrier.wait()
            if index == 2:
                raise OSError('private URL')

        with patch.object(client, 'control', control), patch.object(client, 'transfer', transfer), \
                patch.object(client.time, 'sleep'), contextlib.redirect_stdout(self.output):
            self.assertFalse(client.upload(self.base, *self.files))
        lines = self.output.getvalue().splitlines()
        challenges = json.loads(lines[0].split('=', 1)[1])
        by_index = sorted(proofs, key=proofs.get)
        self.assertEqual(challenges, [hashlib.sha256(p.encode()).hexdigest() for p in by_index])
        self.assertEqual(len(set(challenges)), 3)
        self.assertEqual(calls[:3], [('ready', by_index[0])] * 3)
        self.assertCountEqual(calls[3:], [('begin', p) for p in by_index] +
                              [('finish', by_index[0]), ('cancel', by_index[1]), ('finish', by_index[2])])
        self.assertCountEqual(lines[1:], ['file=1 100% asset_id=asset-1', 'file=2 Failed while sending to R2.',
                                          'file=3 100% asset_id=asset-3'])
        for private in by_index + ['private']:
            self.assertNotIn(private, self.output.getvalue())

    def test_single_file(self):
        with patch.object(client.http.client, 'HTTPSConnection') as connection, \
                patch.object(client.time, 'sleep'), contextlib.redirect_stdout(self.output):
            def reply(status, content=None):
                message = io.BytesIO(json.dumps(content).encode())
                message.status = status
                return message
            conn = connection.return_value
            conn.getresponse.side_effect = [
                reply(204), reply(200, {'part_size': 9, 'urls': ['https://a.r2.cloudflarestorage.com/key?private']}),
                reply(200), reply(200, {'asset_id': 'asset-1'})]
            self.assertTrue(client.upload(self.base, self.files[0]))
            self.assertEqual([call.args[1] for call in conn.request.call_args_list],
                             ['/reference/ready', '/reference/begin', '/reference/finish'])
            conn.send.assert_called_once_with(self.files[0].read_bytes())
        lines = self.output.getvalue().splitlines()
        self.assertRegex(lines[0], r'^challenge=[0-9a-f]{64}$')
        self.assertEqual(lines[1:], ['0%', '99%', '100% asset_id=asset-1'])

    def test_invalid_local_file_does_not_start_upload(self):
        with patch.object(client, 'control') as control, contextlib.redirect_stdout(self.output):
            self.assertFalse(client.upload(self.base, self.files[0].with_suffix('.missing')))
            control.assert_not_called()
        self.assertNotIn('private', self.output.getvalue())
