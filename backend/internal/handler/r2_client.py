"""TokenFree R2 client. Keep the upload proof and signed URLs in memory only."""
import base64
import contextlib
import hashlib
import http.client
import json
import os
import secrets
import sys
import time
from concurrent.futures import ThreadPoolExecutor
from threading import Lock
from urllib.parse import urlsplit


def media_type(data):
    for magic, mime in ((bytes.fromhex('89504e470d0a1a0a'), 'image/png'),
                        (bytes.fromhex('ffd8ff'), 'image/jpeg'), (b'GIF8', 'image/gif'),
                        (b'ID3', 'audio/mpeg'), (b'fLaC', 'audio/flac'), (b'OggS', 'audio/ogg'),
                        (bytes.fromhex('1a45dfa3'), 'video/webm')):
        if data.startswith(magic):
            return mime
    if data[:4] == b'RIFF':
        return {b'WEBP': 'image/webp', b'WAVE': 'audio/wav'}.get(data[8:12])
    if len(data) >= 12 and data[4:8] == b'ftyp':
        if data[8:12] in (b'avif', b'avis', b'heic', b'heix', b'mif1', b'msf1'):
            return None
        return {b'M4A ': 'audio/mp4', b'qt  ': 'video/quicktime'}.get(data[8:12], 'video/mp4')
    if len(data) >= 2 and data[0] == 255 and data[1] & 224 == 224:
        return 'audio/aac' if data[1] & 6 == 0 else 'audio/mpeg'


def control(host, proof, action, payload=None):
    conn = http.client.HTTPSConnection(host.netloc, timeout=45)
    try:
        conn.request('POST', host.path + '/' + action, json.dumps(payload or {}),
                     {'X-Upload-Token': proof, 'Content-Type': 'application/json'})
        reply = conn.getresponse()
        if reply.status == 202:
            return None
        if reply.status == 204:
            return {}
        if reply.status == 429:
            raise UploadError('Upload limit reached. Wait for current transfers to finish.')
        if reply.status == 400:
            raise UploadError('Unsupported file type or size.')
        if reply.status != 200:
            raise UploadError('Upload request failed (HTTP %d).' % reply.status)
        return json.load(reply)
    finally:
        conn.close()


class UploadError(Exception):
    """Only fixed messages are safe to print."""


def wait_for_approval(host, proof):
    # The server approves the whole list atomically. Only poll one identifier.
    deadline = time.monotonic() + 180
    while time.monotonic() < deadline:
        time.sleep(2)
        try:
            if control(host, proof, 'ready') is not None:
                return
        except (OSError, http.client.HTTPException):
            # A lost status response is safe to retry. Never replay a transfer.
            continue
    raise UploadError('Upload approval timed out. No files were sent.')


output_lock = Lock()


def report(line):
    with output_lock:
        print(line, flush=True)


def transfer(source, ticket, size, prefix):
    sent = 0
    report(prefix + '0%')
    for signed in ticket['urls']:
        target = urlsplit(signed)
        if target.scheme != 'https' or not target.hostname.endswith('.r2.cloudflarestorage.com'):
            raise ValueError()
        conn = http.client.HTTPSConnection(target.hostname, timeout=90)
        try:
            left = min(ticket['part_size'], size - sent)
            conn.putrequest('PUT', target.path + '?' + target.query)
            conn.putheader('Content-Length', str(left))
            conn.endheaders()
            while left:
                chunk = source.read(min(256 * 1024, left))
                if not chunk:
                    raise ValueError()
                conn.send(chunk)
                sent += len(chunk)
                left -= len(chunk)
                report(prefix + str(min(99, sent * 100 // size)) + '%')
            if conn.getresponse().status != 200:
                raise UploadError('R2 rejected the transfer.')
        finally:
            conn.close()


def upload_file(host, proof, source, size, mime, prefix):
    stage = 'starting upload'
    try:
        ticket = control(host, proof, 'begin', {'size': size, 'mime_type': mime})
        if not ticket:
            raise UploadError('File was not approved or approval expired.')
        try:
            stage = 'sending to R2'
            transfer(source, ticket, size, prefix)
            stage = 'confirming upload'
            asset = control(host, proof, 'finish')['asset_id']
        except BaseException:
            with contextlib.suppress(Exception):
                control(host, proof, 'cancel')
            raise
        report(prefix + '100% asset_id=' + asset)
        return True
    except UploadError as error:
        report(prefix + str(error))
    except Exception:
        report(prefix + 'Failed while ' + stage + '.')
    return False


def upload(base, *filenames):
    host = urlsplit(base)
    if host.scheme != 'https' or not host.hostname or host.username or host.query or not filenames:
        raise ValueError()
    with contextlib.ExitStack() as files:
        batch = []
        for index, name in enumerate(filenames, 1):
            prefix = 'file=%d ' % index if len(filenames) > 1 else ''
            try:
                source = files.enter_context(open(name, 'rb'))
                size = os.fstat(source.fileno()).st_size
                mime = media_type(source.read(32))
                source.seek(0)
            except OSError:
                report(prefix + 'Cannot read local file.')
                continue
            if not mime or size <= 0:
                report(prefix + 'Unsupported or empty file.')
                continue
            batch.append((secrets.token_hex(32), source, size, mime, prefix))
        if not batch:
            return False
        challenges = [hashlib.sha256(proof.encode()).hexdigest() for proof, *_ in batch]
        if len(batch) == 1:
            report('challenge=' + challenges[0])
        else:
            report('challenges=' + json.dumps(challenges))
        wait_for_approval(host, batch[0][0])
        with ThreadPoolExecutor(max_workers=len(batch)) as pool:
            jobs = [pool.submit(upload_file, host, *item) for item in batch]
            results = [job.result() for job in jobs]
        return len(batch) == len(filenames) and all(results)


def encode_local(filename, destination):
    """Convert a downloaded file locally, without opening a network connection."""
    with open(filename, 'rb') as source, open(destination, 'xb') as output:
        while True:
            # Complete triples avoid padding in the middle of the output.
            chunk = source.read(3 * 64 * 1024)
            if not chunk:
                return
            output.write(base64.b64encode(chunk))


if __name__ == '__main__':
    if sys.argv[1:2] == ['--base64']:
        if len(sys.argv) != 4:
            sys.exit('Usage: client.py --base64 INPUT OUTPUT')
        try:
            encode_local(sys.argv[2], sys.argv[3])
        except OSError:
            sys.exit('Local conversion failed. Check the input and use a new output file.')
    else:
        try:
            if not upload(*sys.argv[1:]):
                sys.exit('Some files failed. Keep successful asset IDs. No generation was submitted.')
        except UploadError as error:
            sys.exit(str(error))
        except (Exception, KeyboardInterrupt):
            sys.exit('R2 upload failed or expired. No generation was submitted.')
