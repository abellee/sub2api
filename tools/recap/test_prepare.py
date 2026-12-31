import io
import json
import tempfile
import unittest
from pathlib import Path
from prepare import build, classify, finish, summarize


class RecapTests(unittest.TestCase):
    def test_ranges_and_overnight(self):
        rows = [(2, '2026-08-26 00:30', '', 2, 0, 0, 0)]
        for day in range(1, 9):
            rows.append((2, f'2026-12-{day:02d} 23:00', 'A', 10, 100, 0, 0))
            rows.append((2, f'2026-12-{day+1:02d} 01:00', 'B', 1, 50, 0, 0))
        r = summarize(reversed(rows))
        self.assertEqual((r['active'], r['streak'], r['calls'], r['tokens']), (10, 9, 90, 1200))
        self.assertEqual((r['detailCalls'], r['peakHour'], r['period']), (88, 23, 'night'))
        self.assertTrue(r['approximate'])
        self.assertEqual(r['firstModel'], '')
        finish({2:r})
        self.assertNotIn('callRank', r)
        self.assertEqual(r['title'], 'night')
        self.assertEqual(len(r['tags']), 2)

    def test_rank_ties_and_minimum(self):
        # Synthetic population counts, no user identities or tasks.
        flat = dict(first='2026-11-01', active=10, peakHour=8, calls=100, tokens=500,
                    period=None, streak=4, explored=0, models=[dict(calls=45)], modelCount=3,
                    peakCalls=12, images=0, videos=0, detailCalls=100)
        group = {i:flat.copy() for i in range(101)}
        for i in (0,1):
            group[i].update(active=11, calls=101)
        finish(group)
        self.assertEqual(group[0]['dayRank'],99)
        self.assertEqual(group[1]['callRank'],99)
        self.assertNotIn('tokenRank',group[0])
        self.assertEqual(group[0]['sameHour'],100)
        for title, delta in [
            ('first',dict(active=1)), ('art',dict(images=24)), ('film',dict(videos=7)),
            ('night',dict(period='night')), ('morning',dict(period='morning')),
            ('wave',dict(callRank=98, detailCalls=10000, images=23)), ('library',dict(tokenRank=96)),
            ('voyager',dict(streak=14)), ('explorer',dict(explored=8)),
            ('partner',dict(models=[dict(calls=98)])), ('spark',dict(peakCalls=55)), ('free',{})
        ]:
            self.assertEqual(classify(flat | delta),title)

    def test_atomic_publication(self):
        data = ('begin,2026-07-27T00:00:00+08:00,2027-01-01T00:00:00+08:00,site\n'
                '2,2026-12-31 23:59:59,A,3,80,0,0\n')
        with tempfile.TemporaryDirectory() as d:
            root=Path(d)
            build(io.StringIO(data+'done\n'),root,{2})
            version=(root/'current').read_text()
            r=json.loads((root/version/'2.json').read_text(encoding='utf8'))
            self.assertEqual(r['through'],'2026-12-31T23:59:59+08:00')
            self.assertEqual(r['calls'],3)
            with self.assertRaises(ValueError):
                build(io.StringIO(data),root,{2})
            self.assertEqual(version,(root/'current').read_text())
