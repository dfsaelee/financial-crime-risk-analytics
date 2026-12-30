"""Preprocessing and ranking checks for the shipped code; no model artifact required."""
import sys
import unittest
from pathlib import Path

import numpy as np
import pandas as pd

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / 'flow-v1' / 'runtime'))
import inference


class InferenceTests(unittest.TestCase):
    def test_frozen_currency_reference_and_unseen_format(self):
        prep = {'amounts': {'A': np.array([10, 20]), 'B': np.array([1000, 2000])}, 'formats': ['Cash']}
        future = pd.DataFrame({'currency': ['A', 'B', 'C', 'A'], 'amount': [15, 1500, 5, 99999],
                               'format': ['Cash', 'Cash', 'Wire', 'Wire'], 'label': 1,
                               'self_transfer': 0, **dict.fromkeys(inference.HISTORY, 0)})
        x = inference.transform(future, prep)
        self.assertEqual(x.amount_percentile.tolist(), [0.5, 0.5, 0.5, 1])
        self.assertEqual(x.unknown_currency.tolist(), [0, 0, 1, 0])
        self.assertNotIn('format_Wire', x.columns)
        self.assertEqual(x.format_Cash.tolist(), [1, 1, 0, 0])
        self.assertNotIn('label', x.columns)
        pd.testing.assert_frame_equal(x.iloc[:1], inference.transform(future.iloc[:1], prep))

    def test_rank_ties_capacity_floor_and_label_independence(self):
        rows = pd.DataFrame({'row': np.arange(105, 0, -1),
                             'time': pd.Timestamp('2022-09-07'), 'label': 0})
        rows.loc[0, 'time'] += pd.Timedelta(minutes=1)
        scores = np.full(len(rows), 0.6)
        scores[:3] = 0.9
        selected = inference.rank(rows, scores)
        self.assertEqual(len(selected), 100)
        self.assertEqual(selected.row.head(4).tolist(), [103, 104, 105, 1])
        pd.testing.assert_frame_equal(selected, inference.rank(rows.assign(label=1), scores))
        self.assertEqual(len(inference.rank(rows, scores, floor=0.8)), 3)
        with self.assertRaises(ValueError):
            inference.rank(rows.assign(row=1), scores)


if __name__ == '__main__':
    unittest.main()
