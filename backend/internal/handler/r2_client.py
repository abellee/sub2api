"""TokenFree R2 client. Keep the upload proof and signed URLs in memory only."""
import hashlib
import http.client
import json
import os
import secrets
import sys
import time
from urllib.parse import urlsplit


def upload(base, filename):
    host = urlsplit(base)
    if host.scheme != 'https' or not host.hostname or host.username or host.query:
        raise ValueError()
    proof = secrets.token_hex(32)

    def control(action, size=0):
        conn = http.client.HTTPSConnection(host.netloc, timeout=45)
        try:
            conn.request('POST', host.path + '/' + action, json.dumps({'size': size}),
                         {'X-Upload-Token': proof, 'Content-Type': 'application/json'})
            reply = conn.getresponse()
            if reply.status == 202:
                return None
            if reply.status == 204:
                return {}
            if reply.status != 200:
                raise ValueError()
            return json.loads(reply.read(65536))
        finally:
            conn.close()

    with open(filename, 'rb') as source:
        size = os.fstat(source.fileno()).st_size
        header = source.read(12)
        if not 0 < size <= 10 << 20 or not (header.startswith((bytes.fromhex('89504e470d0a1a0a'), bytes.fromhex('ffd8ff'))) or
                                          header[:4] == b'RIFF' and header[8:] == b'WEBP'):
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


if __name__ == '__main__':
    try:
        upload(*sys.argv[1:])
    except (Exception, KeyboardInterrupt):
        sys.exit('R2 upload failed or expired. No generation was submitted.')
