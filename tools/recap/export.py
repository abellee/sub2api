"""Read-only site export. Keep aggregate files outside the public web root."""
import csv
import gzip
import hashlib
import json
import os
from pathlib import Path
import subprocess
import sys
import time
from datetime import datetime, timedelta
from prepare import CST, END

# Historical archive and live data are disjoint at Beijing midnight.
ARCHIVE = datetime(2026, 8, 28, tzinfo=CST)
LIVE = datetime(2026, 10, 2, tzinfo=CST)
START = datetime(2026, 7, 27, tzinfo=CST)
EARLY = """
SELECT k.user_id, min(d.created_at)::timestamp, ''::text, count(*), 0, 0, 0
FROM usage_billing_dedup d JOIN api_keys k ON k.id=d.api_key_id
WHERE d.created_at >= '2026-07-27' AND d.created_at < '2026-08-28'
GROUP BY k.user_id, date_trunc('hour', d.created_at)
"""
LIVE_SQL = """
SELECT user_id, min(created_at)::timestamp,
       COALESCE(NULLIF(btrim(requested_model),''),model),
       count(*), sum(input_tokens::bigint+output_tokens+cache_creation_tokens+cache_read_tokens),
       sum(CASE WHEN video_count>0 OR billing_mode='video' THEN 0 ELSE image_count END),
       sum(CASE WHEN video_count>0 THEN video_count WHEN billing_mode='video' THEN 1 ELSE 0 END)
FROM usage_logs
WHERE created_at >= '{start}' AND created_at < '{stop}'
GROUP BY user_id, date_trunc('hour',created_at), COALESCE(NULLIF(btrim(requested_model),''),model)
"""


def archived(path, out):
    meta = json.loads((path / 'manifest.json').read_bytes())['tables']['usage_logs']
    data = path / 'usage_logs.csv.gz'
    with data.open('rb') as f:
        if hashlib.file_digest(f, 'sha256').hexdigest() != meta['archive_sha256']:
            raise ValueError('archive checksum mismatch')
    buckets = {}
    csv.field_size_limit(8 << 20)
    with gzip.open(data, 'rt', newline='') as f:
        for n, r in enumerate(csv.DictReader(f), 1):
            when = datetime.fromisoformat(r['created_at']).astimezone(CST)
            if not ARCHIVE <= when < LIVE:
                continue
            key = r['user_id'], when.replace(minute=0, second=0, microsecond=0), r['requested_model'].strip() or r['model']
            values = buckets.setdefault(key, [when, 0, 0, 0, 0])
            values[0] = min(values[0], when)
            values[1] += 1
            values[2] += sum(int(r[k] or 0) for k in ('input_tokens','output_tokens','cache_creation_tokens','cache_read_tokens'))
            video = int(r['video_count'] or 0) or int(r['billing_mode'] == 'video')
            if video:
                values[4] += video
            else:
                values[3] += int(r['image_count'] or 0)
    if n != meta['rows'] or sum(v[1] for v in buckets.values()) != 365534 - 43384:
        raise ValueError('archive does not match the dashboard totals')
    with out.open('w', newline='', encoding='utf8') as f:
        writer = csv.writer(f)
        for (uid, _, model), (stamp, *v) in buckets.items():
            writer.writerow([uid, stamp.replace(tzinfo=None), model, *v])


def query(psql, sql, target):
    request = f"""SET default_transaction_read_only=on;
SET TIME ZONE 'Asia/Shanghai';
SET statement_timeout='12s';
SET lock_timeout='1s';
SET max_parallel_workers_per_gather=0;
SET client_encoding='UTF8';
COPY ({sql}) TO STDOUT WITH (FORMAT CSV);"""
    tmp = target.with_suffix('.partial')
    with tmp.open('wb') as file:
        subprocess.run(psql, input=request.encode(), stdout=file, check=True, timeout=21)
    tmp.replace(target)


def export(directory, archive, psql, through):
    directory.mkdir(mode=0o700, exist_ok=True, parents=True)
    files = [directory/'early.csv', directory/'archive.csv']
    if not files[0].exists():
        query(psql, EARLY, files[0])
    if not files[1].exists():
        tmp = files[1].with_suffix('.partial')
        archived(archive, tmp)
        tmp.replace(files[1])
    print('Historical ranges ready', flush=True)
    start = LIVE
    while start < through:
        stop = min(start + timedelta(hours=6), through)
        path = directory / (start.strftime('%m%d%H') + '-' + stop.strftime('%m%d%H%M%S') + '.csv')
        files.append(path)
        if not path.exists():
            while os.getloadavg()[0] > os.cpu_count() * .85 or (directory / 'pause').exists():
                time.sleep(5)
            query(psql, LIVE_SQL.format(start=start.isoformat(), stop=stop.isoformat()), path)
            time.sleep(.5)
        if stop.hour == 0:
            print('Through', stop, flush=True)
        start = stop
    query(psql, 'SELECT id FROM users WHERE deleted_at IS NULL', directory/'users.csv')
    target = directory/'export.csv'
    tmp = target.with_suffix('.partial')
    with tmp.open('wb') as f:
        f.write(f'begin,{START.isoformat()},{through.isoformat()},site\n'.encode())
        for path in files:
            with path.open('rb') as chunk:
                for block in iter(lambda: chunk.read(65536), b''):
                    f.write(block)
        f.write(b'done\n')
    tmp.replace(target)


if __name__ == '__main__':
    os.umask(0o077)
    # psql can be wrapped by a local container launcher. No passwords in argv.
    workspace, archive, *cmd = sys.argv[1:]
    through = min(END, datetime.now(CST).replace(second=0, microsecond=0))
    export(Path(workspace), Path(archive), cmd + ['-X', '-qAt', '-v', 'ON_ERROR_STOP=1'], through)
