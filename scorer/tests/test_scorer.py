"""Checks for the self-contained scorer package; no model artifact required."""
import hashlib
import importlib.util
import json
import unittest
from pathlib import Path

import pandas as pd

PACKAGE = Path(__file__).resolve().parents[1] / 'flow-v1'
ENTRY = PACKAGE / 'score_day.py'
spec = importlib.util.spec_from_file_location('flow_scorer', ENTRY)
scorer = importlib.util.module_from_spec(spec)
spec.loader.exec_module(scorer)


def day():
    rows = pd.read_csv(PACKAGE.parent / 'example-day.csv')
    return rows.assign(time=pd.to_datetime(rows.time))


class ScorerPackageTests(unittest.TestCase):
    def test_runtime_files_match_manifest_and_are_local(self):
        manifest = json.loads((PACKAGE / 'manifest.json').read_text(encoding='utf-8'))
        for name, expected in manifest['code_sha256'].items():
            self.assertEqual(hashlib.sha256((PACKAGE / name).read_bytes()).hexdigest(), expected, name)
        for module in [scorer.inference, scorer.features, scorer.features.ml]:
            self.assertTrue(Path(module.__file__).resolve().is_relative_to(PACKAGE / 'runtime'))

    def test_no_labels_or_conflicting_ids(self):
        rows = day()
        with self.assertRaises(ValueError):
            scorer.validate(rows.assign(label=1))
        conflict = pd.concat([rows, rows.iloc[[0]].assign(amount=3)], ignore_index=True)
        with self.assertRaises(ValueError):
            scorer.validate(conflict)
        duplicate = pd.concat([rows, rows.iloc[[0]]], ignore_index=True)
        self.assertEqual(len(scorer.validate(duplicate)), len(rows))

    def test_future_and_same_minute_do_not_change_earlier_features(self):
        rows = day()
        base, extra = scorer.features.features(rows)
        future = rows.iloc[[0]].assign(row=3, time=pd.Timestamp('2022-09-11 09:03'))
        new_base, new_extra = scorer.features.features(pd.concat([rows, future], ignore_index=True))
        pd.testing.assert_frame_equal(base, new_base.loc[base.index])
        pd.testing.assert_frame_equal(extra, new_extra.loc[extra.index])
        peer = rows.iloc[[0]].assign(row=4, time=rows.loc[1, 'time'])
        peer_base, peer_extra = scorer.features.features(pd.concat([rows, peer], ignore_index=True))
        pd.testing.assert_series_equal(base.loc[1], peer_base.loc[1])
        pd.testing.assert_series_equal(extra.loc[1], peer_extra.loc[1])


if __name__ == '__main__':
    unittest.main()
