"""Build private 2026 recap snapshots from PostgreSQL usage aggregates (Python 3.10+)."""
import argparse
from bisect import bisect_left
from collections import Counter, defaultdict
import csv
from datetime import date, datetime, timedelta, timezone
from itertools import groupby
import json
import os
from pathlib import Path
import sqlite3
import tempfile
import uuid

CST = timezone(timedelta(hours=8))
END = datetime(2027, 1, 1, tzinfo=CST)
DAY = timedelta(days=1)
DETAIL = date(2026, 8, 28)


def summarize(rows):
    days, models, model_days = Counter(), Counter(), defaultdict(set)
    hours = [0] * 24
    hour_days = [set() for _ in hours]
    windows = {'night': set(), 'morning': set()}
    tokens = images = videos = 0
    first = None
    uncertain = False
    for _, stamp, model, calls, units, pics, clips in rows:
        moment = datetime.fromisoformat(stamp)
        day, h = moment.date(), moment.hour
        if first is None or (moment, model) < first:
            first = (moment, model)
        uncertain |= day == date(2026,8,26) and h == 0
        tokens += units
        images += pics
        videos += clips
        days[day] += calls
        hours[h] += calls
        hour_days[h].add(day)
        if model:
            models[model] += calls
            model_days[model].add(day)
        if h >= 23 or h < 5:
            windows['night'].add(day if h == 23 else day - DAY)
        elif h < 9:
            windows['morning'].add(day)

    active = sorted(days)
    streak = longest = 0
    prev = None
    for d in active:
        streak = streak + 1 if prev and d - prev == DAY else 1
        longest = max(longest, streak)
        prev = d
    top = sorted(models, key=lambda m: (-models[m], m))[:3]
    peak = max(active, key=days.get)
    hour = hours.index(max(hours))
    calls = sum(hours)
    # A tie or approximately continuous automated traffic isn't a personal habit.
    typical = hours.count(hours[hour]) == 1 and hours[hour] * 16 >= calls and len(hour_days[hour]) >= 3
    period = None
    if typical:
        for name, total, matches in [
            ('night', hours[23]+sum(hours[:5]), hour == 23 or hour < 5),
            ('morning', sum(hours[5:9]), 5 <= hour < 9),
        ]:
            if matches and len(windows[name]) >= 7 and total * 100 >= 35 * calls:
                period = name

    return dict(first=first[0].isoformat(timespec='minutes'), firstModel=first[1], detailCalls=sum(models.values()),
                partial=active[0] < DETAIL, approximate=uncertain,
                daily={d.isoformat(): days[d] for d in active}, active=len(active), streak=longest,
                calls=calls, tokens=tokens, images=images, videos=videos,
                peakDate=peak.isoformat(), peakCalls=days[peak], hours=hours,
                peakHour=hour if typical else None, peakDays=len(hour_days[hour]) if typical else 0,
                period=period, modelCount=len(models),
                explored=sum(len(v) >= 3 for v in model_days.values()),
                models=[dict(name=m, calls=models[m]) for m in top])


def classify(r):
    if r['active'] < 3:
        return 'first'
    if r['videos'] >= max(5, r['detailCalls'] * .05) and r['videos'] >= r['images']:
        return 'film'
    if r['images'] >= max(20, r['detailCalls'] * .1):
        return 'art'
    if r['period']:
        return r['period']
    if r.get('callRank', 0) >= 95:
        return 'wave'
    if r.get('tokenRank', 0) >= 95:
        return 'library'
    if r['streak'] >= 14:
        return 'voyager'
    if r['explored'] >= 8:
        return 'explorer'
    if r['active'] >= 7 and r['models'] and r['models'][0]['calls'] * 5 >= r['calls'] * 4:
        return 'partner'
    if r['peakCalls'] >= 50 and r['peakCalls'] * r['active'] >= r['calls'] * 3:
        return 'spark'
    return 'free'


def finish(reports):
    groups = defaultdict(list)
    hours = Counter()
    for r in reports.values():
        groups[r['first'][:7]].append(r['active'])
        if r['peakHour'] is not None and r['active'] >= 7:
            hours[r['peakHour']] += 1
    for group in groups.values():
        group.sort()
    calls = sorted(r['calls'] for r in reports.values())
    tokens = sorted(r['tokens'] for r in reports.values())
    population = sum(hours.values())
    for r in reports.values():
        for key, values, value in [
            ('dayRank', groups[r['first'][:7]], r['active']),
            ('callRank', calls, r['calls']), ('tokenRank', tokens, r['tokens'])
        ]:
            if len(values) > 100:
                rank = bisect_left(values, value) * 100 // (len(values) - 1)
                if rank >= 50:
                    r[key] = rank
        h = r['peakHour']
        if population >= 100 and hours[h] >= 10 and r['active'] >= 7:
            r['sameHour'] = round(hours[h] * 100 / population, 1)
        r['title'] = classify(r)
        # Tags use real milestones and omit model names, hours, fees and ranks.
        if r['explored'] >= 8 and r['title'] != 'explorer':
            badge = '模型探索达人'
        elif r['streak'] >= 2:
            badge = f"连续 {r['streak']} 天"
        elif r['modelCount'] > 1:
            badge = '好奇心满帆'
        else:
            badge = '星光初现' if r['active'] == 1 else '自在启航'
        r['tags'] = [badge, f"活跃 {r['active']} 天"]
        del r['explored']


def build(stream, root, users):
    reader = csv.reader(stream, strict=True)
    begin, start, end, scope = next(reader)
    if begin != 'begin' or scope != 'site':
        raise ValueError('expected a recap export')
    start, end = datetime.fromisoformat(start), datetime.fromisoformat(end)
    if not start < end <= END:
        raise ValueError('invalid report dates')
    # Sort on scratch disk, retaining only each user's compact report in memory.
    reports = {}
    db = sqlite3.connect('')
    try:
        db.execute('CREATE TABLE usage(uid INTEGER, stamp TEXT, model TEXT, calls INTEGER, tokens INTEGER, images INTEGER, videos INTEGER)')
        for row in reader:
            if not row or row == ['']:
                continue
            if row == ['done']:
                break
            uid, stamp, model, *counts = row
            if int(uid) not in users:
                continue
            db.execute('INSERT INTO usage VALUES(?,?,?,?,?,?,?)', (int(uid), stamp, model, *map(int, counts)))
        else:
            raise ValueError('export interrupted, keeping current version')
        if any(row for row in reader):
            raise ValueError('unexpected rows after export')
        for uid, rows in groupby(db.execute('SELECT * FROM usage ORDER BY uid'), lambda row: row[0]):
            reports[uid] = summarize(rows)
    finally:
        db.close()
    if sum(r['calls'] - r['detailCalls'] for r in reports.values()) > 43383:
        raise ValueError('duplicate historical records')
    if not reports:
        raise ValueError('no usage in export, keeping current version')
    finish(reports)
    print("Population:",len(users),"active:",len(reports),"calls:",sum(r['calls'] for r in reports.values()),"early:",sum(r['partial'] for r in reports.values()))
    print("Titles:",dict(Counter(r['title'] for r in reports.values())))
    for uid in users - reports.keys():
        reports[uid] = dict(state='empty')
    root.mkdir(mode=0o700, parents=True, exist_ok=True)
    version = uuid.uuid4().hex
    folder = root / version
    folder.mkdir(mode=0o700)
    for uid, report in reports.items():
        report.setdefault('state','ready')
        report.update(start=start.date().isoformat(),
                      through=(end - timedelta(microseconds=1)).astimezone(CST).isoformat(timespec='seconds'))
        (folder / f'{uid}.json').write_text(json.dumps(report, ensure_ascii=False, separators=(',', ':')), encoding='utf8')
    with tempfile.NamedTemporaryFile(dir=root, delete=False, mode='w') as marker:
        marker.write(version)
    os.replace(marker.name, root / 'current')
    print(f"Prepared {len(reports)} report(s), through {report['through']}, version {version}")


if __name__ == '__main__':
    cli = argparse.ArgumentParser(description=__doc__)
    cli.add_argument('directory', type=Path)
    cli.add_argument('output', type=Path)
    args = cli.parse_args()
    users = {int(v) for v in (args.directory/'users.csv').read_text().splitlines()}
    with (args.directory/'export.csv').open(encoding='utf-8-sig', newline='') as stream:
        build(stream, args.output, users)
