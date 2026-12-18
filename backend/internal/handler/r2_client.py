"""TokenFree R2 client. Keep the upload proof and signed URLs in memory only."""
import base64
import hashlib
import http.client
import json
import os
import secrets
import sys
import time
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


def upload(base, filename):
    host = urlsplit(base)
    if host.scheme != 'https' or not host.hostname or host.username or host.query:
        raise ValueError()
    proof = secrets.token_hex(32)

    def control(action, size=0):
        conn = http.client.HTTPSConnection(host.netloc, timeout=45)
        try:
            conn.request('POST', host.path + '/' + action, json.dumps({'size': size, 'mime_type': mime}),
                         {'X-Upload-Token': proof, 'Content-Type': 'application/json'})
            reply = conn.getresponse()
            if reply.status == 202:
                return None
            if reply.status == 204:
                return {}
            if reply.status != 200:
                raise ValueError()
            return json.load(reply)
        finally:
            conn.close()

    with open(filename, 'rb') as source:
        size = os.fstat(source.fileno()).st_size
        header = source.read(32)
        mime = media_type(header)
        if not mime or size <= 0:
            raise ValueError()
        source.seek(0)
        print('challenge=' + hashlib.sha256(proof.encode()).hexdigest(), flush=True)
        for _ in range(55):
            time.sleep(2)
            ticket = control('begin', size)
            if ticket:
                break
        else:
            raise TimeoutError()
        try:
            sent = 0
            print('0%', flush=True)
            for signed in ticket.pop('urls'):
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
                        print(str(min(99, sent * 100 // size)) + '%', flush=True)
                    if conn.getresponse().status != 200:
                        raise ValueError()
                finally:
                    conn.close()
            result = control('finish')
        except BaseException:
            control('cancel')
            raise
        print('100% asset_id=' + result['asset_id'], flush=True)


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
            upload(*sys.argv[1:])
        except (Exception, KeyboardInterrupt):
            sys.exit('R2 upload failed or expired. No generation was submitted.')
