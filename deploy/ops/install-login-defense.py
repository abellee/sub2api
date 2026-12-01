#!/usr/bin/env python3
"""Install the main site's OpenResty login defense, with checks and rollback."""
import argparse
import datetime
import http.client
import json
import os
import pathlib
import re
import shutil
import socket
import ssl
import subprocess
import sys
import time

NGINX = '/usr/local/openresty/nginx/sbin/nginx'
CONTAINER_CONF = '/usr/local/openresty/nginx/conf/conf.d/'
CONF_DIR = pathlib.Path('/opt/sub2api-services/incoming/rootfs/opt/1panel/apps/openresty/openresty/conf/conf.d')


def nginx(*args):
    subprocess.run(['docker', 'exec', 'openresty', NGINX, *args], check=True)


def write_atomic(path, data, mode=0o644):
    temporary = path.with_name('.' + path.name + '.login-defense-tmp')
    temporary.write_bytes(data)
    temporary.chmod(mode)
    os.replace(temporary, path)


def probe(host, method='GET', path='/', headers=None, body=None):
    context = ssl._create_unverified_context()
    connection = http.client.HTTPSConnection(host, 443, timeout=15, context=context)
    try:
        # Connect locally while sending the real hostname in TLS SNI.
        connection.sock = context.wrap_socket(socket.create_connection(('127.0.0.1', 443), timeout=15),
                                              server_hostname=host)
        connection.request(method, path, body=body,
                           headers={'Host': host, 'User-Agent': 'TokenFree-User2-LoginGuard-Check', **(headers or {})})
        response = connection.getresponse()
        return response.status, response.read(65536), response.getheader('Location')
    finally:
        connection.close()


def user2_email():
    app = json.loads(subprocess.check_output(['docker', 'inspect', '1Panel-sub2api-Sz9h']))[0]
    user = next(e.split('=', 1)[1] for e in app['Config']['Env'] if e.startswith('DATABASE_USER='))
    sql = "BEGIN READ ONLY; SET LOCAL statement_timeout=5000; SELECT email FROM users WHERE id=2 AND deleted_at IS NULL; COMMIT;"
    email = subprocess.check_output(['docker', 'exec', '-i', 'sub2api-pg-replica', 'psql', '-X', '-qAt',
                                     '-v', 'ON_ERROR_STOP=1', '-U', user, '-d', 'sub2api'], input=sql.encode()).decode().strip()
    if not email or '\n' in email:
        raise RuntimeError('user 2 login sample is unavailable')
    return email


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--source-dir', type=pathlib.Path,
                        default=pathlib.Path(__file__).resolve().parents[1] / 'openresty')
    parser.add_argument('--test-script', type=pathlib.Path,
                        default=pathlib.Path(__file__).resolve().parents[1] / 'tests/test_openresty_login_defense.py')
    args = parser.parse_args()
    email = user2_email()
    for name in ['cloudflare-ipv4.inc', 'cloudflare-ipv6.inc']:
        if (CONF_DIR / name).read_bytes() != (args.source_dir / name).read_bytes():
            raise RuntimeError('Cloudflare range list differs: ' + name)
    planned = {CONF_DIR / name: (args.source_dir / name).read_bytes()
               for name in ['ip-pzone.conf', 'ip-pzone-server.inc']}
    include = '    include ' + CONTAINER_CONF + 'ip-pzone-server.inc;'
    sites = []
    for path in sorted(CONF_DIR.glob('*.conf')):
        text = path.read_text()
        if 'auth-default-admin.inc' not in text:
            continue
        sites.append(path.name)
        if include not in text:
            text, count = re.subn(r'(^[ \t]*server_name[^;\n]*;[ \t]*$)',
                                  lambda match: match[0] + '\n' + include, text, flags=re.MULTILINE)
            if count < 1:
                raise RuntimeError('No server_name found in ' + path.name)
            planned[path] = text.encode()
    if not {'tokenfree.dev.conf', 'llmfree.work.conf'}.issubset(sites):
        raise RuntimeError('Main site configuration not found')
    stamp = datetime.datetime.now(datetime.timezone.utc).strftime('%Y%m%dT%H%M%SZ')
    backup = pathlib.Path('/root/login-entry-defense-' + stamp)
    backup.mkdir(mode=0o700)
    originals = {}
    modes = {}
    for path in planned:
        originals[path] = path.read_bytes() if path.exists() else None
        modes[path] = path.stat().st_mode & 0o777 if path.exists() else 0o644
        if path.exists():
            shutil.copy2(path, backup / path.name)
    manifest = {'sites': sites, 'files': {str(p): data is not None for p, data in originals.items()},
                'source_dir': str(args.source_dir)}
    (backup / 'manifest.json').write_text(json.dumps(manifest, indent=2))
    reloaded = False
    try:
        for path, data in planned.items():
            if (path.read_bytes() if path.exists() else None) != originals[path]:
                raise RuntimeError('Configuration changed during preparation: ' + path.name)
            write_atomic(path, data, modes[path])
        # All files are complete before this single validation and rollout batch.
        nginx('-t')
        subprocess.run([sys.executable, str(args.test_script), '--source-dir', str(args.source_dir)], check=True)
        nginx('-s', 'reload')
        reloaded = True
        for _ in range(50):
            if probe('tokenfree.dev', 'POST', '/api/v1/auth/login', body='{}')[0] == 403:
                break
            time.sleep(0.1)
        else:
            raise RuntimeError('New login rule did not become active')
        checks = []
        body = json.dumps({'email': email, 'password': ''})
        for host in ['tokenfree.dev', 'www.tokenfree.dev', 'llmfree.work', 'www.llmfree.work']:
            assert probe(host)[0] == 200, (host, 'home page')
            good = {'Origin': 'https://' + host, 'Content-Type': 'application/json', 'Sec-Fetch-Site': 'same-origin'}
            assert probe(host, 'POST', '/api/v1/auth/login', body=body)[0] == 403, (host, 'missing source')
            assert probe(host, 'POST', '/api/v1/auth/login', {**good, 'Origin': 'https://evil.example'}, body)[0] == 403, (host, 'foreign source')
            assert probe(host, 'POST', '/api/v1/auth/login', {**good, 'Content-Type': 'text/plain'}, body)[0] == 415, (host, 'non JSON')
            status, _, _ = probe(host, 'POST', '/api/v1/auth/login', good, body)
            # The existing public-error filter replaces the backend's error body.
            assert status == 400, (host, 'normal request must reach existing validation', status)
            status, _, _ = probe(host, 'POST', '/api/v1/auth/login',
                                        {**good, 'CF-Connecting-IP': '119.237.62.219', 'X-Forwarded-For': '141.11.42.125'}, body)
            assert status == 400, (host, 'spoofed forwarding headers')
            checks.append({'host': host, 'checks_passed': 6})
        result = {'backup': str(backup), 'sites': sites, 'live_checks': checks,
                  'user2_sample_used': True, 'password_authentication_attempted': False}
        (backup / 'result.json').write_text(json.dumps(result, indent=2))
        print(json.dumps(result))
    except BaseException:
        for path, data in originals.items():
            if data is None:
                path.unlink(missing_ok=True)
            else:
                write_atomic(path, data, modes[path])
        nginx('-t')
        if reloaded:
            nginx('-s', 'reload')
        raise


if __name__ == '__main__':
    main()
