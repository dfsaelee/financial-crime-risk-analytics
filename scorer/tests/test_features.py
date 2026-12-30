"""History checks for the shipped feature code; no model artifact required."""
import json
import sys
import unittest
from pathlib import Path

import numpy as np
import pandas as pd

PACKAGE = Path(__file__).resolve().parents[1] / 'flow-v1'
sys.path.insert(0, str(PACKAGE / 'runtime'))
import base_features
import flow_features
import inference


def edges_frame(edges):
    return pd.DataFrame([
        {'row': row, 'time': pd.Timestamp('2022-09-01') + pd.Timedelta(minutes=minute),
         'sender': sender, 'recipient': recipient, 'label': row % 2,
         'amount': 1000000, 'currency': 'US Dollar', 'format': 'Wire'}
        for row, (minute, sender, recipient) in enumerate(edges)
    ])


def payments_frame():
    data = pd.DataFrame({
        'row': range(7), 'sender': ['1:A', '2:B', '1:A', '1:A', '1:A', '1:A', '1:A'],
        'recipient': ['1:A', '1:A', '3:C', '3:C', '3:C', '3:C', '3:C'],
        'currency': ['USD', 'EUR', 'USD', 'USD', 'EUR', 'USD', 'USD'],
        'receiving_currency': ['USD'] * 7, 'amount': [10, 50, 10, 10, 10, 20, 10],
        'received': [10, 10, 10, 10, 10, 20, 10], 'format': 'ACH', 'label': 1,
    })
    data['time'] = pd.Timestamp('2022-09-01') + pd.to_timedelta([0, 5, 5, 6, 6, 65, 66], unit='min')
    return data


class BaseFeatureTests(unittest.TestCase):
    def test_strict_history_matches_reference_with_ties_and_self_transfers(self):
        rows = edges_frame([(2, 'A', 'B'), (1, 'A', 'B'), (1, 'A', 'B'), (1, 'B', 'A'),
                            (2, 'A', 'C'), (2, 'C', 'B'), (3, 'A', 'A'), (4, 'A', 'B')])
        actual = base_features.features(rows)
        for row in rows.itertuples():
            past = [r for r in rows.itertuples() if r.time < row.time and r.sender != r.recipient]
            sent = [r.recipient for r in past if r.sender == row.sender]
            received = [r.sender for r in past if r.recipient == row.recipient]
            expected = {
                'sender_sent': len(sent), 'recipient_received': len(received),
                'sender_recipients': len(set(sent)), 'recipient_senders': len(set(received)),
                'prior_pair_count': sent.count(row.recipient),
                'sender_received': sum(r.recipient == row.sender for r in past),
                'recipient_sent': sum(r.sender == row.recipient for r in past),
                'self_transfer': int(row.sender == row.recipient),
            }
            self.assertEqual(actual.loc[row.row, list(expected)].to_dict(), expected)
        shuffled = base_features.features(rows.sample(frac=1, random_state=3))
        pd.testing.assert_frame_equal(actual, shuffled.sort_index())

    def test_labels_ids_and_future_events_cannot_change_features(self):
        rows = edges_frame([(0, 'A', 'B'), (1, 'B', 'A'), (1, 'B', 'A'), (2, 'A', 'B')])
        actual = base_features.features(rows)
        self.assertEqual(set(actual.columns), {
            'amount', 'currency', 'format', 'self_transfer', 'sender_sent', 'sender_received',
            'recipient_received', 'recipient_sent', 'sender_recipients', 'recipient_senders',
            'prior_pair_count',
        })
        changed = rows.assign(label=1 - rows.label, sender=rows.sender + 'x', recipient=rows.recipient + 'x')
        pd.testing.assert_frame_equal(actual, base_features.features(changed))
        pd.testing.assert_frame_equal(actual, base_features.features(rows.drop(columns='label')))
        pd.testing.assert_frame_equal(actual.iloc[:2], base_features.features(rows.iloc[:2]))

    def test_more_than_one_day_is_rejected(self):
        first = edges_frame([(0, 'A', 'B'), (1, 'B', 'A')])
        second = first.assign(row=first.row + len(first), time=first.time + pd.Timedelta(days=1))
        with self.assertRaisesRegex(ValueError, 'exactly one day'):
            base_features.features(pd.concat([first, second]))


class FlowFeatureTests(unittest.TestCase):
    def test_currency_and_same_minute(self):
        _, features = flow_features.features(payments_frame())
        self.assertEqual(features.sender_inbound_match.tolist(), [0, 0, 0, 1, 0, 0, 1])
        self.assertEqual(features.sender_paid_repeat.tolist(), [0, 0, 0, 1, 0, 0, 1])
        self.assertEqual(features.recipient_received_repeat.tolist(), [0, 0, 0, 1, 1, 0, 1])
        self.assertEqual(features.minutes_since_inbound.tolist(), [1440, 1440, 1440, 1, 1, 60, 61])
        self.assertAlmostEqual(features.loc[5, 'sender_in_60m'], np.log(2), places=6)
        self.assertEqual(features.loc[6, 'sender_in_60m'], 0)
        self.assertAlmostEqual(features.loc[6, 'vs_sender_paid'], np.log(11) - np.log(1 + 40/3), places=6)
        self.assertEqual(features.loc[4, 'vs_sender_paid'], 0)
        self.assertEqual(features.loc[2, 'between_banks'], 1)
        self.assertEqual(features.loc[4, 'currency_change'], 1)

    def test_no_future_or_label_dependence(self):
        day = payments_frame()
        base, extra = flow_features.features(day)
        changed = day.assign(label=0).sample(frac=1, random_state=42)
        new_base, new_extra = flow_features.features(changed)
        pd.testing.assert_frame_equal(base, new_base.sort_index())
        pd.testing.assert_frame_equal(extra, new_extra.sort_index())
        short = flow_features.features(day.iloc[:4].drop(columns='label'))[1]
        pd.testing.assert_frame_equal(extra.iloc[:4], short)
        manifest = json.loads((PACKAGE / 'manifest.json').read_text(encoding='utf-8'))
        prep = {'amounts': {}, 'formats': ['ACH', 'Bitcoin', 'Cash', 'Cheque', 'Credit Card',
                                           'Reinvestment', 'Wire']}
        columns = [*inference.transform(base, prep).columns, *extra.columns]
        self.assertEqual(len(columns), len(set(columns)))
        self.assertEqual(set(columns), set(manifest['features']))

    def test_prior_history_against_direct_filtering(self):
        rng = np.random.default_rng(42)
        n = 250
        source, target = rng.integers(0, 10, size=(2, n))
        minute = rng.integers(0, 1440, size=n)
        valid = rng.random(n) > 0.1
        values = rng.integers(1, 100, size=n)
        counts, means = flow_features.history(source, target, minute, valid, values)
        recent, gaps = flow_features.history(source, target, minute, valid)
        for i in range(n):
            prior = (source == target[i]) & (minute < minute[i]) & valid
            self.assertEqual(counts[i], prior.sum())
            self.assertEqual(recent[i], (prior & (minute >= minute[i]-60)).sum())
            self.assertEqual(gaps[i], minute[i]-minute[prior].max() if prior.any() else 1440)
            self.assertAlmostEqual(means[i], values[prior].mean() if prior.any() else 0)


if __name__ == '__main__':
    unittest.main()
