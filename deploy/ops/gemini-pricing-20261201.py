#!/usr/bin/env python3
"""One-time main-site repricing. Defaults to a read-only preview; --apply runs at 10:00 CST.

Source: https://aistudio.google.com/docs/pricing (verified 2026-12-01).
Requires the main server's existing python3-yaml, Docker and administrator key.
"""
import copy
import datetime as dt
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import tempfile
import time
import urllib.request

import yaml

DATA = Path('/opt/1panel/apps/sub2api/sub2api/data')
STATE = Path('/root/gemini-pricing-20261201')
CONTAINER = '1Panel-sub2api-Sz9h'
MODELS = ('gemini-4-argon', 'gemini-4-carbon')
RATES = {
    'input_cost_per_token': 4e-6,
    'output_cost_per_token': 20e-6,
    'cache_read_input_token_cost': 0.2e-6,
}
START = dt.datetime.fromisoformat('2026-12-01T10:00:00+08:00')


def run(*args):
    return subprocess.check_output(args, text=True, stderr=subprocess.PIPE).strip()


def atomic_write(path, content, mode=0o644):
    previous = path.stat() if path.exists() else None
    fd, name = tempfile.mkstemp(prefix=path.name + '.', dir=path.parent)
    try:
        with os.fdopen(fd, 'w') as out:
            out.write(content)
            out.flush()
            os.fsync(out.fileno())
        os.chmod(name, previous.st_mode & 0o777 if previous else mode)
        if previous:
            os.chown(name, previous.st_uid, previous.st_gid)
        os.replace(name, path)
    finally:
        if os.path.exists(name):
            os.unlink(name)


def patched_config(text):
    config = yaml.safe_load(text) or {}
    pricing = dict(config.get('pricing') or {})
    existing = pricing.get('override_file', '')
    if existing not in ('', './data/pricing_overrides.json', '/app/data/pricing_overrides.json'):
        raise RuntimeError('Unexpected pricing override path; inspect before changing it')
    pricing['override_file'] = '/app/data/pricing_overrides.json'
    section = yaml.safe_dump({'pricing': pricing}, sort_keys=False)
    # Replace only the pricing section, preserving credentials and all other text.
    result, count = re.subn(r'^pricing:[^\n]*(?:\n(?:[ \t]+[^\n]*|[ \t]*(?=\n|$)))*',
                            lambda _: section.rstrip(), text, flags=re.M)
    if not count:
        result = text.rstrip() + '\n\n' + section
    if count > 1:
        raise RuntimeError('Duplicate pricing section')
    expected = copy.deepcopy(config)
    expected['pricing'] = pricing
    assert yaml.safe_load(result) == expected
    return result


def patched_prices(prices):
    result = copy.deepcopy(prices)
    for model in MODELS:
        result.setdefault(model, {}).update(RATES)
    return result


def patched_channel(entries):
    result = []
    matched = False
    carbon = {'gemini-4-carbon' + suffix for suffix in ('', '-low', '-medium', '-high', '-tiered')}
    for original in entries:
        entry = copy.deepcopy(original)
        selected = [m for m in entry['models'] if m in carbon]
        if not selected:
            result.append(entry)
            continue
        if entry.get('billing_mode', 'token') != 'token' or entry.get('intervals'):
            raise RuntimeError('Channel 26 Carbon billing changed; manual review required')
        matched = True
        others = [m for m in entry['models'] if m not in carbon]
        if others:
            retained = copy.deepcopy(entry)
            retained['models'] = others
            result.append(retained)
        entry['models'] = selected
        entry.update(input_price=4e-6, output_price=20e-6, cache_read_price=0.2e-6)
        result.append(entry)
    if not matched:
        raise RuntimeError('Channel 26 Carbon price not found')
    return result


def admin_key():
    return run('docker', 'exec', 'sub2api-pg-replica', 'psql', '-X', '-At',
               '-U', 'user_5WkaRX', '-d', 'sub2api', '-v', 'ON_ERROR_STOP=1',
               '-c', "SELECT value FROM settings WHERE key='admin_api_key'")


def api(key, route, body=None):
    request = urllib.request.Request('http://127.0.0.1:8080/api/v1/admin/' + route,
        data=None if body is None else json.dumps(body).encode(),
        headers={'x-api-key': key, 'Content-Type': 'application/json'},
        method='GET' if body is None else 'PUT')
    with urllib.request.urlopen(request, timeout=20) as response:
        payload = json.load(response)
    if payload.get('code') != 0:
        raise RuntimeError('Admin API rejected ' + route)
    return payload['data']


def self_test():
    text = 'server:\n  port: 8080\n# keep\npricing:\n  remote_url: https://example.com\nother:\n  enabled: true\n'
    result = patched_config(text)
    assert '# keep' in result and yaml.safe_load(result)['other']['enabled']
    assert patched_config(result) == result
    assert yaml.safe_load(patched_config('server: {}\n'))['server'] == {}
    before = {'unrelated': {'input_cost_per_token': 123}, MODELS[0]: {'mode': 'chat'}}
    after = patched_prices(before)
    assert before[MODELS[0]] == {'mode': 'chat'} and after['unrelated'] == before['unrelated']
    assert after[MODELS[0]]['mode'] == 'chat' and after[MODELS[1]]['input_cost_per_token'] == 4e-6
    assert not any('priority' in field for card in after.values() for field in card)
    assert patched_prices({MODELS[0]: {'input_cost_per_token_priority': 3.6e-6}})[MODELS[0]]['input_cost_per_token_priority'] == 3.6e-6
    original = [{'models': ['gemini-4-carbon', 'gemini-4-carbon-high', 'gemini-4-barium'],
                 'billing_mode': 'token', 'input_price': 2e-6, 'fast_multiplier': 1.8}]
    entries = patched_channel(original)
    assert entries[0]['models'] == ['gemini-4-barium'] and entries[0]['input_price'] == 2e-6
    assert entries[1]['input_price'] == 4e-6 and entries[1]['fast_multiplier'] == 1.8
    assert patched_channel(entries) == entries and original[0]['input_price'] == 2e-6
    print('Self-check passed: configuration, rates, idempotence, and Barium isolation')


def main():
    if '--self-test' in sys.argv:
        self_test()
        return
    apply = '--apply' in sys.argv
    if apply and dt.datetime.now(dt.timezone.utc) < START:
        raise RuntimeError('Refusing to change prices before 2026-12-01 10:00 Asia/Shanghai')
    if (STATE / 'completed.json').exists():
        print('Already completed; no changes')
        return
    config_path = DATA / 'config.yaml'
    override_path = DATA / 'pricing_overrides.json'
    text = config_path.read_text()
    config = patched_config(text)
    override = json.loads(override_path.read_text()) if override_path.exists() else {}
    prices = patched_prices(override)
    container = json.loads(run('docker', 'inspect', CONTAINER))[0]
    if any(e.startswith('PRICING_OVERRIDE_FILE=') for e in container['Config']['Env']):
        raise RuntimeError('Environment overrides pricing configuration')
    key = admin_key()
    if not key:
        raise RuntimeError('Existing administrator key unavailable')
    channel = api(key, 'channels/26')
    channel_prices = patched_channel(channel['model_pricing'])
    print(json.dumps({'apply': apply, 'scheduled_at': START.isoformat(),
                      'models': MODELS, 'rates_per_token': RATES,
                      'channel': 26, 'channel_entries_after': len(channel_prices)}))
    if not apply:
        print('Read-only preview passed; live prices were not changed')
        return
    STATE.mkdir(mode=0o700, parents=True, exist_ok=True)
    for name, content in (
        ('config.yaml.before', text),
        ('overrides.before.json', json.dumps(override, indent=2)),
        ('channel26.before.json', json.dumps(channel, indent=2)),
    ):
        if not (STATE / name).exists():
            atomic_write(STATE / name, content, 0o600)
    atomic_write(override_path, json.dumps(prices, indent=2) + '\n')
    atomic_write(config_path, config)
    api(key, 'channels/26', {'model_pricing': channel_prices})
    run('docker', 'restart', '--time', '20', CONTAINER)
    deadline = time.monotonic() + 120
    while True:
        try:
            with urllib.request.urlopen('http://127.0.0.1:8080/health', timeout=3) as response:
                assert response.status == 200
            break
        except Exception:
            if time.monotonic() >= deadline:
                raise RuntimeError('Backend did not become healthy; backups are in ' + str(STATE))
            time.sleep(1)
    for model in MODELS:
        for suffix in ('', '-low', '-medium', '-high'):
            card = api(key, 'channels/model-pricing?model=' + model + suffix)
            assert card['found'] and card['input_price'] == 4e-6
            assert card['output_price'] == 20e-6 and card['cache_read_price'] == 0.2e-6
    actual = api(key, 'channels/26')['model_pricing']
    assert patched_channel(actual) == actual
    barium = [p for p in actual if 'gemini-4-barium' in p['models']]
    expected_barium = [p for p in channel_prices if 'gemini-4-barium' in p['models']]
    assert len(barium) == len(expected_barium)
    for got, expected in zip(barium, expected_barium):
        for field in ('input_price', 'output_price', 'cache_read_price', 'cache_write_price'):
            assert got.get(field) == expected.get(field)
    atomic_write(STATE / 'completed.json', json.dumps({
        'completed_at': dt.datetime.now(dt.timezone.utc).isoformat(),
        'models': MODELS, 'verified_aliases': 8, 'channel': 26,
        'source': 'https://aistudio.google.com/docs/pricing',
    }, indent=2) + '\n', 0o600)
    print('Completed: default prices, 8 model names, channel 26, and backend health verified')


if __name__ == '__main__':
    main()
