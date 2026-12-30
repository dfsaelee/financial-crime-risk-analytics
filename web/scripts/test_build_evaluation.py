"""Checks for the evaluation data generator, using made-up inputs."""
import contextlib
import csv
import hashlib
import io
import json
import tempfile
import unittest
from pathlib import Path
from unittest import mock

import build_evaluation as generator

COLUMNS = ['period', 'model', 'group', *generator.COUNTS, 'precision', 'recall']


def make_row(period, queue, group, counts):
    reviewed, positives, found = counts['reviewed'], counts['positives'], counts['found']
    return {
        'period': period, 'model': queue, 'group': group, **counts,
        'precision': found / reviewed if reviewed else '',
        'recall': found / positives if positives else '',
    }


def make_metrics():
    """Rows keyed by (period, queue, group). Each day has 30 ACH and 20 other payments."""
    ach = dict(transactions=30, positives=7, eligible=30, reviewed=5, found=3, missed=4)
    other = dict(transactions=20, positives=3, eligible=20, reviewed=0, found=0, missed=3)
    rows = {}
    for queue in generator.QUEUES:
        for period in ['all', *generator.DAYS]:
            days = 10 if period == 'all' else 1
            for group, parts in [('all', [ach, other]), ('ACH', [ach]), ('non-ACH', [other])]:
                counts = generator.add(parts * days, generator.COUNTS)
                rows[period, queue, group] = make_row(period, queue, group, counts)
    return rows


def make_quiet_days():
    daily = [dict(date=date, transactions=10 * n, positives=3 * n, reviewed=2 * n, found=n)
             for n, date in enumerate(generator.QUIET_DATES, start=1)]
    return {'boosted': {**generator.add(daily, generator.PERIOD_COUNTS), 'daily': daily}}


class BuildEvaluationTests(unittest.TestCase):
    def setUp(self):
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.docs = Path(folder.name) / 'docs'
        self.output = Path(folder.name) / 'out' / 'results.json'
        self.output.parent.mkdir()
        self.metrics = make_metrics()
        self.quiet_days = make_quiet_days()

    def run_generator(self, rows=None):
        for file in [generator.METRICS, generator.QUIET_DAYS]:
            (self.docs / file).parent.mkdir(parents=True, exist_ok=True)
        with open(self.docs / generator.METRICS, 'w', encoding='utf-8', newline='') as file:
            writer = csv.DictWriter(file, COLUMNS)
            writer.writeheader()
            writer.writerows(self.metrics.values() if rows is None else rows)
        (self.docs / generator.QUIET_DAYS).write_text(json.dumps(self.quiet_days), encoding='utf-8')
        with contextlib.redirect_stdout(io.StringIO()):
            generator.main(self.docs, self.output)

    def assert_rejected(self, message, rows=None):
        self.output.write_bytes(b'old')
        with self.assertRaisesRegex(SystemExit, message):
            self.run_generator(rows)
        self.assert_old_file_untouched()

    def assert_old_file_untouched(self):
        self.assertEqual(self.output.read_bytes(), b'old')
        self.assertEqual(list(self.output.parent.iterdir()), [self.output])

    def test_valid_input(self):
        self.run_generator()
        result = json.loads(self.output.read_text(encoding='utf-8'))

        self.assertEqual([queue['id'] for queue in result['queues']], generator.QUEUES)
        flow = result['queues'][0]
        self.assertEqual(flow['all'], dict(
            transactions=500, positives=100, eligible=500, reviewed=50, found=30, missed=70))
        self.assertEqual(flow['ach']['transactions'], 300)
        self.assertEqual(flow['nonAch']['reviewed'], 0)
        self.assertEqual([day['day'] for day in flow['days']], generator.DAYS)
        self.assertEqual(flow['days'][0], dict(
            day='2022-09-07', transactions=50, positives=10, eligible=50, reviewed=5, found=3, missed=7))
        self.assertEqual(result['quietDays'], {
            'all': dict(transactions=550, positives=165, reviewed=110, found=55),
            'busy': dict(transactions=30, positives=9, reviewed=6, found=3),
            'quiet': dict(transactions=520, positives=156, reviewed=104, found=52),
        })
        self.assertEqual(result['sources'], [
            {'file': file, 'sha256': hashlib.sha256((self.docs / file).read_bytes()).hexdigest()}
            for file in [generator.METRICS, generator.QUIET_DAYS]])

    def test_second_run_is_identical(self):
        self.run_generator()
        first = self.output.read_bytes()
        self.run_generator()
        self.assertEqual(self.output.read_bytes(), first)
        self.assertNotIn(b'\r', first)
        self.assertTrue(first.endswith(b'}\n'))

    def test_rejects_wrong_rows(self):
        rows = list(self.metrics.values())
        unknown = [*rows[:-1], {**rows[-1], 'model': 'other'}]
        for name, bad in [('missing', rows[:-1]), ('extra', [*rows, rows[0]]),
                          ('duplicate', [*rows[:-1], rows[0]]), ('unknown', unknown)]:
            with self.subTest(name):
                self.assert_rejected('expected 132 rows', bad)

    def test_rejects_a_count_that_is_not_whole(self):
        self.metrics['all', 'flow', 'all']['eligible'] = '1.5'
        self.assert_rejected('eligible is not a whole number')

    def test_rejects_found_plus_missed_mismatch(self):
        self.metrics['all', 'flow', 'all']['missed'] += 1
        self.assert_rejected('found \\+ missed')

    def test_rejects_days_that_do_not_add_up(self):
        for group in ['all', 'ACH']:
            self.metrics['all', 'rules', group]['eligible'] += 1
        self.assert_rejected('ten days do not add up')

    def test_rejects_groups_that_do_not_add_up(self):
        for period in ['all', '2022-09-09']:
            self.metrics[period, 'rules', 'all']['eligible'] += 1
        self.assert_rejected('ACH \\+ non-ACH')

    def test_rejects_queues_that_disagree(self):
        for name in ['transactions', 'positives']:
            with self.subTest(name):
                self.metrics = make_metrics()
                for period in ['all', '2022-09-09']:
                    for group in ['all', 'ACH']:
                        key = (period, 'rules', group)
                        counts = {column: self.metrics[key][column] for column in generator.COUNTS}
                        counts[name] += 1
                        counts['missed'] = counts['positives'] - counts['found']
                        self.metrics[key] = make_row(*key, counts)
                self.assert_rejected(f'queues disagree on {name}')

    def test_rejects_wrong_rates(self):
        key = ('all', 'flow', 'all')
        for column in ['precision', 'recall']:
            correct = self.metrics[key][column]
            for bad in [correct + 2e-12, 'nan', '']:
                with self.subTest(column=column, bad=bad):
                    self.metrics[key][column] = bad
                    self.assert_rejected(f'{column}: rate')
            self.metrics[key][column] = correct

    def test_rejects_a_precision_without_reviews(self):
        self.metrics['all', 'flow', 'non-ACH']['precision'] = '0.0'
        self.assert_rejected('denominator is 0')

    def test_rejects_quiet_days_that_do_not_add_up(self):
        self.quiet_days['boosted']['found'] += 1
        self.assert_rejected('boosted totals')

    def test_rejects_wrong_quiet_dates(self):
        self.quiet_days['boosted']['daily'].reverse()
        self.assert_rejected('in order')

    def test_rejects_unexpected_quiet_structure(self):
        del self.quiet_days['boosted']['daily'][0]['found']
        self.assert_rejected('unexpected structure')

    def test_missing_source(self):
        self.output.write_bytes(b'old')
        with self.assertRaisesRegex(SystemExit, 'metrics.csv'):
            generator.main(self.docs, self.output)
        self.assert_old_file_untouched()

    def test_failed_write_keeps_the_old_file(self):
        with mock.patch.object(generator.os, 'replace', side_effect=OSError('disk error')):
            self.assert_rejected('disk error')


if __name__ == '__main__':
    unittest.main()
