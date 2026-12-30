"""Checks for the replay day preparation script, using small made-up inputs."""
import contextlib
import csv
import hashlib
import importlib.util
import io
import json
import tempfile
import unittest
from pathlib import Path

ENTRY = Path(__file__).resolve().parents[1] / 'prepare_days.py'
spec = importlib.util.spec_from_file_location('prepare_days', ENTRY)
prepare_days = importlib.util.module_from_spec(spec)
spec.loader.exec_module(prepare_days)

HEADER = ('Timestamp,From Bank,Account,To Bank,Account,Amount Received,Receiving Currency,'
          'Amount Paid,Payment Currency,Payment Format,Is Laundering\n')
ROWS = [
    '2022/09/09 00:20,010,A1,000,B1,12.5,Euro,9007199254.740993,US Dollar,Wire,1\n',
    '2022/09/10 23:59,03208,A2,001,B2,0.01,US Dollar,0.000001,US Dollar,Cheque,0\n',
    '2022/09/09 00:00,7,A3,7,A3,3,Yen,3,Yen,ACH,0\n',
]


class PrepareDaysTests(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name)
        self.output = self.root / 'days'

    def source(self, text=HEADER + ''.join(ROWS), name='source.csv'):
        path = self.root / name
        path.write_text(text, encoding='utf-8', newline='')
        return path

    def run_script(self, *arguments):
        errors = io.StringIO()
        with contextlib.redirect_stdout(io.StringIO()), contextlib.redirect_stderr(errors):
            try:
                prepare_days.main([*map(str, arguments), '--output', str(self.output)])
            except SystemExit as stop:
                return stop.code, errors.getvalue()
        return 0, ''

    def prepare(self, source, *days, dataset='Small'):
        return self.run_script('--source', source, '--dataset', dataset, '--days', *days)

    def catalog(self):
        return json.loads((self.output / 'days.json').read_text(encoding='utf-8'))

    def day_file(self, day):
        [entry] = [item for item in self.catalog() if item['day'] == day]
        with open(self.output / entry['file'], newline='', encoding='utf-8') as file:
            return list(csv.reader(file))

    def snapshot(self):
        return {path.name: path.read_bytes() for path in self.output.iterdir()}

    def test_normalizes_rows_and_writes_no_label(self):
        source = self.source()
        self.assertEqual(self.prepare(source, '2022-09-10', '2022-09-09'), (0, ''))
        columns = ['row', 'time', 'sender', 'recipient', 'currency', 'amount', 'received',
                   'receiving_currency', 'format']
        # Rows keep their source position and order; amount is the paid side.
        self.assertEqual(self.day_file('2022-09-09'), [
            columns,
            ['0', '2022-09-09 00:20', '10:A1', '0:B1', 'US Dollar', '9007199254740993',
             '12500000', 'Euro', 'Wire'],
            ['2', '2022-09-09 00:00', '7:A3', '7:A3', 'Yen', '3000000', '3000000', 'Yen', 'ACH'],
        ])
        self.assertEqual(self.day_file('2022-09-10'), [
            columns,
            ['1', '2022-09-10 23:59', '3208:A2', '1:B2', 'US Dollar', '1', '10000',
             'US Dollar', 'Cheque'],
        ])
        digest = hashlib.sha256(source.read_bytes()).hexdigest()
        self.assertEqual(
            [(e['dataset'], e['day'], e['source_sha256'], e['rows']) for e in self.catalog()],
            [('Small', '2022-09-09', digest, 2), ('Small', '2022-09-10', digest, 1)])
        self.assertEqual(sorted(self.snapshot()),
                         sorted(['days.json', *(e['file'] for e in self.catalog())]))

    def test_merges_by_source_and_day(self):
        first = self.source()
        self.prepare(first, '2022-09-10')
        self.prepare(first, '2022-09-09')
        self.prepare(first, '2022-09-09')
        other = self.source(HEADER + ROWS[0], 'other.csv')
        self.prepare(other, '2022-09-09', dataset='Medium')
        self.assertEqual([(e['day'], e['dataset'], e['rows']) for e in self.catalog()], [
            ('2022-09-09', 'Medium', 1), ('2022-09-09', 'Small', 2), ('2022-09-10', 'Small', 1)])
        self.assertEqual(len({e['file'] for e in self.catalog()}), 3)

        # The same date and dataset name from another source must not overwrite a file.
        small = self.output / self.catalog()[1]['file']
        content = small.read_bytes()
        self.prepare(other, '2022-09-09', dataset='Small')
        self.assertEqual(small.read_bytes(), content)

    def test_failures_leave_the_old_catalog_untouched(self):
        self.prepare(self.source(), '2022-09-09')
        before = self.snapshot()
        good = HEADER + ''.join(ROWS)
        bad_row = '2022/09/09 01:00,1,A,2,B,1,Euro,{},Euro,Wire,0\n'
        cases = {
            'missing day': (good, ['2022-09-09', '2022-09-11'], 'no rows for 2022-09-11'),
            'unknown header': (good.replace('Is Laundering', 'Label'), [], 'unknown header'),
            'empty file': ('', [], 'unknown header'),
            'short row': (good + '2022/09/09 01:00,1,A\n', [], 'line 5: expected 11 fields'),
            'blank line': (good + '\n' + ROWS[0], [], 'line 5: expected 11 fields'),
            'bad time on another day': (good + bad_row.format(1).replace('09/09', '13/40'),
                                        [], 'line 5'),
            'seven decimals': (good + bad_row.format('1.0000001'), [], 'at most six places'),
            'negative amount': (good + bad_row.format('-1'), [], 'nonnegative'),
            'exponent amount': (good + bad_row.format('1e3'), [], 'nonnegative'),
            'huge amount': (good + bad_row.format('9' * 20), [], 'too large'),
            'empty account': (good + bad_row.format(1).replace(',A,', ',,'), [], 'invalid bank'),
            'empty bank': (good + bad_row.format(1).replace(',1,A,', ',,A,'), [], 'invalid bank'),
            'empty currency': (good + bad_row.format(1).replace(',Euro,Wire', ',,Wire'),
                               [], 'empty currency'),
            'unclosed quote': (good + '"2022/09/09', [], 'unexpected end of data'),
        }
        for name, (text, days, message) in cases.items():
            with self.subTest(name):
                code, errors = self.prepare(self.source(text, 'bad.csv'), *days or ['2022-09-09'])
                self.assertEqual(code, 1)
                self.assertIn(message, errors)
                self.assertEqual(self.snapshot(), before)

    def test_adds_a_fixture_and_rejects_a_changed_one(self):
        fixture = self.root / 'fixture'
        fixture.mkdir()
        content = b'row,time\r\n5,2022-09-11 00:00\r\n'
        (fixture / 'transactions.csv').write_bytes(content)
        (fixture / 'fixture.json').write_text(json.dumps({
            'date': '2022-09-11', 'rows': 1, 'source_sha256': 'a' * 64,
            'sha256': {'transactions.csv': hashlib.sha256(content).hexdigest()}}))
        self.prepare(self.source(), '2022-09-09')
        arguments = ('--fixture', fixture, '--dataset', 'Medium')
        self.assertEqual(self.run_script(*arguments), (0, ''))
        added = self.catalog()[-1]
        self.assertEqual((added['dataset'], added['day'], added['source_sha256'], added['rows']),
                         ('Medium', '2022-09-11', 'a' * 64, 1))
        self.assertEqual((self.output / added['file']).read_bytes(), content)

        before = self.snapshot()
        (fixture / 'transactions.csv').write_bytes(content + b'6,2022-09-11 00:00\r\n')
        code, errors = self.run_script(*arguments)
        self.assertEqual(code, 1)
        self.assertIn('SHA-256 does not match', errors)
        self.assertEqual(self.snapshot(), before)


if __name__ == '__main__':
    unittest.main()
