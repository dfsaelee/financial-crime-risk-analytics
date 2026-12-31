"""Tests on a few rows of made-up data."""
import json
import tempfile
import unittest
from pathlib import Path

import pandas as pd

import evaluate
import train

HEADER = ('Timestamp,From Bank,Account,To Bank,Account,Amount Received,Receiving Currency,'
          'Amount Paid,Payment Currency,Payment Format,Is Laundering')


def line(time, amount='10.5', label=0):
    return f'{time},010,A,000,B,{amount},US Dollar,{amount},US Dollar,ACH,{label}'


def load(lines, first, last):
    with tempfile.TemporaryDirectory() as folder:
        path = Path(folder) / 'payments.csv'
        path.write_text('\n'.join([HEADER, *lines]), encoding='utf-8')
        return train.load_days(path, first, last)


def queue(rows):
    return pd.DataFrame({'row': rows})


class TrainingTests(unittest.TestCase):
    def test_days_outside_the_range_are_left_out(self):
        days = load([line('2022/08/31 23:59'), line('2022/09/01 00:00'),
                     line('2022/09/02 23:59', '0.000001'), line('2022/09/03 00:00')],
                    '2022-09-01', '2022-09-02')
        self.assertEqual(list(days), ['2022-09-01', '2022-09-02'])
        second = days['2022-09-02'].iloc[0]
        self.assertEqual((second.row, second.amount, second.sender, second.recipient),
                         (2, 1, '10:A', '0:B'))

    def test_labels_do_not_change_the_inputs(self):
        def inputs(label):
            lines = [line('2022/09/01 00:01', label=label), line('2022/09/01 00:02', label=label)]
            return train.inputs(load(lines, '2022-09-01', '2022-09-01')['2022-09-01'])

        for unmarked, marked in zip(inputs(0), inputs(1)):
            pd.testing.assert_frame_equal(unmarked, marked)
            self.assertNotIn('label', marked)

    def test_extra_columns_follow_the_manifest(self):
        day = load([line('2022/09/01 00:01')], '2022-09-01', '2022-09-01')['2022-09-01']
        _, extra = train.inputs(day)
        manifest = json.loads((train.PACKAGE / 'manifest.json').read_text(encoding='utf-8'))
        self.assertEqual(list(extra), manifest['features'][-16:])

    def test_alternating_starts_with_the_original_and_skips_duplicates(self):
        picked = evaluate.alternate(queue([1, 2, 3]), queue([4, 1, 5]))
        self.assertEqual(picked.row.tolist(), [1, 4, 2, 3, 5])

    def test_alternating_stops_at_100(self):
        picked = evaluate.alternate(queue(range(100)), queue(range(100, 200)))
        self.assertEqual(picked.row.tolist(), [row for i in range(50) for row in (i, 100 + i)])

    def test_precision_and_recall(self):
        labels = pd.Series([1, 0, 1, 1, 0], index=[10, 11, 12, 13, 14])
        counts = evaluate.count(queue([10, 11]), labels)
        self.assertEqual(counts, {'found': 1, 'reviewed': 2, 'positives': 3})
        self.assertEqual(evaluate.rates(**counts), (1 / 2, 1 / 3))


if __name__ == '__main__':
    unittest.main()
