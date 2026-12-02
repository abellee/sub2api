#!/usr/bin/env python3
"""Exercise the real OpenResty rules on an isolated loopback listener."""
import argparse
import http.client
import json
import pathlib
import subprocess
import tempfile
import time
import uuid


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--container', default='openresty')
    parser.add_argument('--source-dir', type=pathlib.Path,
                        default=pathlib.Path(__file__).resolve().parents[1] / 'openresty')
    args = parser.parse_args()
    nginx = '/usr/local/openresty/nginx/sbin/nginx'
    docker = ['docker', 'exec', args.container]
    prefix = '/tmp/login-defense-' + uuid.uuid4().hex
    process = None
    with tempfile.TemporaryDirectory(prefix='login-defense-') as local:
        local = pathlib.Path(local)
        for name in ['ip-pzone.conf', 'ip-pzone-server.inc', 'cloudflare-ipv4.inc', 'cloudflare-ipv6.inc']:
            text = (args.source_dir / name).read_text()
            text = text.replace('/usr/local/openresty/nginx/conf/conf.d/', prefix + '/')
            (local / name).write_text(text)
        (local / 'nginx.conf').write_text('''
worker_processes 1;
pid PREFIX/nginx.pid;
error_log PREFIX/error.log;
events { worker_connections 64; }
http {
    access_log off;
    include PREFIX/ip-pzone.conf;
    server {
        listen 127.0.0.1:19990;
        server_name tokenfree.dev;
        # Only this isolated listener permits a simulated proxy peer.
        set_real_ip_from 127.0.0.1;
        real_ip_header X-Test-Peer;
        header_filter_by_lua_block {
            ngx.header["X-Test-Error-Filter"] = "inherited"
            if ngx.status >= 400 then ngx.header.content_length = nil end
        }
        body_filter_by_lua_block {
            if ngx.status >= 400 then ngx.arg[1] = "generic error" end
        }
        include PREFIX/ip-pzone-server.inc;
        location /redirect { return 301 https://tokenfree.dev/; }
        location / { content_by_lua_block { ngx.say("passed") } }
    }
    server {
        listen 127.0.0.1:19991;
        server_name tokenfree.dev;
        set_real_ip_from 127.0.0.1;
        real_ip_header X-Test-Peer;
        location / { content_by_lua_block { ngx.say("passed") } }
    }
}
'''.replace('PREFIX', prefix))
        subprocess.run(docker + ['mkdir', '-p', prefix], check=True)
        subprocess.run(['docker', 'cp', str(local) + '/.', args.container + ':' + prefix],
                       check=True, stdout=subprocess.DEVNULL)
        try:
            process = subprocess.Popen(docker + [nginx, '-p', prefix + '/', '-c',
                                                 prefix + '/nginx.conf', '-g', 'daemon off;'],
                                       stdout=subprocess.DEVNULL, stderr=subprocess.PIPE)
            for _ in range(50):
                try:
                    connection = http.client.HTTPConnection('127.0.0.1', 19990, timeout=1)
                    connection.request('GET', '/ready', headers={'Host': 'tokenfree.dev'})
                    response = connection.getresponse()
                    response.read()
                    connection.close()
                    break
                except OSError:
                    if process.poll() is not None:
                        raise RuntimeError(process.stderr.read().decode())
                    time.sleep(0.1)
            else:
                raise RuntimeError('isolated OpenResty did not start')

            good = {'Origin': 'https://tokenfree.dev', 'Content-Type': 'application/json',
                    'Sec-Fetch-Site': 'same-origin'}
            cases = [
                ('direct blocked IP', 'GET', '/?private=value', {'X-Test-Peer': '141.11.42.125'}, 403),
                ('second blocked IP', 'POST', '/api/v1/auth/login', {'X-Test-Peer': '119.237.62.219'}, 403),
                ('existing blocked IP', 'GET', '/', {'X-Test-Peer': '39.109.62.142'}, 403),
                ('released shared exit', 'GET', '/dashboard', {'X-Test-Peer': '134.195.101.194'}, 200),
                ('released exit through Cloudflare', 'GET', '/dashboard', {'X-Test-Peer': '162.158.1.1', 'CF-Connecting-IP': '134.195.101.194'}, 200),
                ('trusted Cloudflare source', 'GET', '/', {'X-Test-Peer': '162.158.1.1', 'CF-Connecting-IP': '119.237.62.219'}, 403),
                ('trusted IPv6 Cloudflare source', 'GET', '/', {'X-Test-Peer': '2606:4700::1', 'CF-Connecting-IP': '141.11.42.125'}, 403),
                ('blocked model API', 'POST', '/v1/responses', {'X-Test-Peer': '141.11.42.125'}, 403),
                ('blocked HEAD', 'HEAD', '/', {'X-Test-Peer': '141.11.42.125'}, 403),
                ('blocked before HTTPS redirect', 'GET', '/redirect', {'X-Test-Peer': '141.11.42.125'}, 403),
                ('untrusted CF header', 'GET', '/', {'X-Test-Peer': '198.51.100.4', 'CF-Connecting-IP': '119.237.62.219'}, 200),
                ('untrusted forwarded header', 'GET', '/', {'X-Test-Peer': '198.51.100.4', 'X-Forwarded-For': '119.237.62.219'}, 200),
                ('benign Cloudflare user', 'GET', '/', {'X-Test-Peer': '162.158.1.1', 'CF-Connecting-IP': '198.51.100.4'}, 200),
                ('missing browser source', 'POST', '/api/v1/auth/login', {'Content-Type': 'application/json'}, 403),
                ('foreign source', 'POST', '/api/v1/auth/login', {**good, 'Origin': 'https://evil.example'}, 403),
                ('suffix spoof', 'POST', '/api/v1/auth/login', {**good, 'Origin': 'https://tokenfree.dev.evil.example'}, 403),
                ('origin with path', 'POST', '/api/v1/auth/login', {**good, 'Origin': 'https://tokenfree.dev/path'}, 403),
                ('insecure origin', 'POST', '/api/v1/auth/login', {**good, 'Origin': 'http://tokenfree.dev'}, 403),
                ('foreign origin with local referer', 'POST', '/api/v1/auth/login', {**good, 'Origin': 'https://evil.example', 'Referer': 'https://tokenfree.dev/login'}, 403),
                ('cross-site metadata', 'POST', '/api/v1/auth/login', {**good, 'Sec-Fetch-Site': 'cross-site'}, 403),
                ('non-JSON login', 'POST', '/api/v1/auth/login', {**good, 'Content-Type': 'text/plain'}, 415),
                ('JSON lookalike', 'POST', '/api/v1/auth/login', {**good, 'Content-Type': 'application/json-evil'}, 415),
                ('normal browser login', 'POST', '/api/v1/auth/login', good, 200),
                ('JSON charset', 'POST', '/api/v1/auth/login', {**good, 'Content-Type': 'application/json; charset=utf-8'}, 200),
                ('same-origin referer fallback', 'POST', '/api/v1/auth/login', {'Referer': 'https://tokenfree.dev/login', 'Content-Type': 'application/json'}, 200),
                ('2FA source check', 'POST', '/api/v1/auth/login/2fa', {'Content-Type': 'application/json'}, 403),
                ('normal 2FA', 'POST', '/api/v1/auth/login/2fa', good, 200),
                ('model API unaffected', 'POST', '/v1/responses', {}, 200),
            ]
            checks = 0
            for port, label, method, path, extra, expected in [
                (19990, *case) for case in cases
            ] + [(19991, *case) for case in cases if 'blocked' in case[0] or 'Cloudflare source' in case[0]]:
                connection = http.client.HTTPConnection('127.0.0.1', port, timeout=5)
                connection.request(method, path, body='{}' if method == 'POST' else None,
                                   headers={'Host': 'tokenfree.dev', **extra})
                response = connection.getresponse()
                body = response.read()
                assert response.status == expected, (label, response.status, expected, body)
                if expected == 403 and ('blocked' in label or 'Cloudflare source' in label):
                    assert response.getheader('Location') is None, label
                    assert response.getheader('Content-Type') == 'text/plain; charset=utf-8', label
                    assert response.getheader('Cache-Control') == 'no-store', label
                    assert response.getheader('X-Test-Error-Filter') is None, label
                    assert body == (b'' if method == 'HEAD' else
                                    '因违规操作已被拦截，如为误判，请联系管理员'.encode()), (label, body)
                connection.close()
                checks += 1
            print(json.dumps({'isolated_checks_passed': checks}))
        except BaseException:
            subprocess.run(docker + ['tail', '-n', '20', prefix + '/error.log'], check=False)
            raise
        finally:
            if process is not None and process.poll() is None:
                subprocess.run(docker + [nginx, '-p', prefix + '/', '-c', prefix + '/nginx.conf',
                                         '-s', 'quit'], check=True, stdout=subprocess.DEVNULL,
                               stderr=subprocess.DEVNULL)
                process.communicate(timeout=15)
            subprocess.run(docker + ['rm', '-rf', '--', prefix], check=True)


if __name__ == '__main__':
    main()
