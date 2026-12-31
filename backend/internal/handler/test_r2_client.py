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
        proxies = patch.object(client, 'getproxies', return_value={})
        self.proxies = proxies.start()
        self.addCleanup(proxies.stop)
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
        challenges = json.loads(lines[0])['challenges']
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
        self.assertRegex(json.loads(lines[0])['challenge'], r'^[0-9a-f]{64}$')
        self.assertEqual(lines[1:], ['0%', '99%', '100% asset_id=asset-1'])

    def test_retries_only_interrupted_part(self):
        urls = ['https://a.r2.cloudflarestorage.com/key?private=%d' % i for i in range(2)]
        ticket = {'part_size': 5, 'urls': urls, 'expires_in': 300}
        with patch.object(client, 'control', side_effect=[{}, ticket, {'asset_id': 'asset-1'}]) as control, \
                patch.object(client.http.client, 'HTTPSConnection') as connection, \
                patch.object(client.time, 'sleep'), contextlib.redirect_stdout(self.output):
            conn = connection.return_value
            ok = http_reply(200)
            conn.getresponse.side_effect = [ok, TimeoutError('private'), http_reply(503), ok]
            self.assertTrue(client.upload(self.base, self.files[0]))
        data = self.files[0].read_bytes()
        self.assertEqual([c.args[0] for c in conn.send.call_args_list], [data[:5]] + [data[5:]] * 3)
        self.assertEqual([c.args[1] for c in conn.putrequest.call_args_list],
                         ['/key?private=0'] + ['/key?private=1'] * 3)
        self.assertEqual([c.args[2] for c in control.call_args_list], ['ready', 'begin', 'finish'])
        self.assertEqual(self.output.getvalue().count('Retrying'), 2)
        self.assertNotIn('private', self.output.getvalue())

    def test_failure_reports_only_safe_category(self):
        for error, attempts, reason, status in [
                (http_reply(403), 1, 'http', 403),
                (client.ssl.SSLCertVerificationError('private'), 1, 'certificate', 0),
                (ConnectionResetError('private'), 3, 'connection', 0),
                (TimeoutError('private'), 3, 'timeout', 0),
                (http_reply(429), 3, 'http', 429)]:
            ticket = {'part_size': 9, 'urls': ['https://a.r2.cloudflarestorage.com/key?private']}
            with self.subTest(reason=reason, status=status), \
                    patch.object(client, 'control', side_effect=[{}, ticket, {}]) as control, \
                    patch.object(client.http.client, 'HTTPSConnection') as connection, \
                    patch.object(client.time, 'sleep'), contextlib.redirect_stdout(self.output):
                conn = connection.return_value
                conn.getresponse.side_effect = [error] * attempts
                self.assertFalse(client.upload(self.base, self.files[0]))
                self.assertEqual(conn.send.call_count, attempts)
                self.assertEqual([c.args[2] for c in control.call_args_list], ['ready', 'begin', 'cancel'])
                self.assertEqual(control.call_args.args[3], {'reason': reason, 'status': status})
                self.assertNotIn('private', self.output.getvalue())
                self.assertNotIn('100%', self.output.getvalue())

    def test_expired_ticket_no_put(self):
        ticket = {'part_size': 9, 'urls': ['https://a.r2.cloudflarestorage.com/key'], 'expires_in': 0}
        with patch.object(client, 'control', side_effect=[{}, ticket, {}]) as control, \
                patch.object(client, 'send_part') as put, patch.object(client.time, 'sleep'), \
                contextlib.redirect_stdout(self.output):
            self.assertFalse(client.upload(self.base, self.files[0]))
            put.assert_not_called()
            self.assertEqual(control.call_args.args[3]['reason'], 'expired')

    def test_lost_finish_never_replays_or_cancels(self):
        for result in (None, {'asset_id': 'asset-1'}):
            output = io.StringIO()
            with patch.object(client, 'control', side_effect=[
                    {}, {'part_size': 9}, TimeoutError('private'), None, TimeoutError(), result]) as control, \
                    patch.object(client, 'transfer') as transfer, patch.object(client.time, 'sleep'), \
                    contextlib.redirect_stdout(output):
                self.assertEqual(client.upload(self.base, self.files[0]), bool(result))
                transfer.assert_called_once()
                self.assertEqual([c.args[2] for c in control.call_args_list],
                                 ['ready', 'begin', 'finish', 'status', 'status', 'status'])
                self.assertEqual('100%' in output.getvalue(), bool(result))
                self.assertNotIn('private', output.getvalue())

    def test_proxy_tunnel_and_bypass(self):
        self.proxies.return_value = {'https': 'http://user:password@proxy.test:8080'}
        with patch.object(client, 'proxy_bypass', side_effect=[False, True]), \
                patch.object(client.http.client, 'HTTPSConnection') as connection:
            conn = client.connection(client.urlsplit('https://a.r2.cloudflarestorage.com/key'), 60)
            connection.assert_called_once_with('proxy.test', 8080, timeout=60)
            conn.set_tunnel.assert_called_once_with('a.r2.cloudflarestorage.com', 443,
                                                    {'Proxy-Authorization': 'Basic dXNlcjpwYXNzd29yZA=='})
            client.connection(client.urlsplit(self.base), 45)
            connection.assert_called_with('example.test', timeout=45)
            self.assertEqual(conn.set_tunnel.call_count, 1)

    def test_invalid_local_file_does_not_start_upload(self):
        with patch.object(client, 'control') as control, contextlib.redirect_stdout(self.output):
            self.assertFalse(client.upload(self.base, self.files[0].with_suffix('.missing')))
            control.assert_not_called()
        self.assertNotIn('private', self.output.getvalue())


def http_reply(status):
    response = io.BytesIO()
    response.status = status
    return response
