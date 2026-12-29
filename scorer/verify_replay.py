"""Compare replay scores by source row and the ordered analyst responses against the fixture."""
import argparse
import csv
import hashlib
import json
import math
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
FIXTURE = ROOT / 'docs' / 'replay-fixture'


def read_json(path):
    return json.loads(path.read_text(encoding='utf-8'))


def verify(store, response, elapsed=None):
    fixture = read_json(FIXTURE / 'fixture.json')
    for name, expected in fixture['sha256'].items():
        with (FIXTURE / name).open('rb') as file:
            if hashlib.file_digest(file, 'sha256').hexdigest() != expected:
                raise ValueError(f'Fixture checksum mismatch for {name}')
    directory = store / fixture['source_sha256'] / fixture['date']
    summary = read_json(directory / 'summary.json')
    if (summary['rows'], summary['reviews'], summary['model_version']) != (
            fixture['rows'], fixture['review_count'], 'flow-v1'):
        raise ValueError('Unexpected replay summary')
    scores = {}
    with (FIXTURE / 'expected-scores.csv').open(newline='') as file:
        for row in csv.DictReader(file):
            key = int(row['row'])
            if key in scores:
                raise ValueError(f'Duplicate offline ID {key}')
            scores[key] = float(row['score'])
    if len(scores) != fixture['rows']:
        raise ValueError('Incomplete offline scores')
    maximum = 0.
    with (directory / 'scores.csv').open(newline='') as file:
        for row in csv.DictReader(file):
            key = int(row['row'])
            if key not in scores or row['model_version'] != summary['model_version']:
                raise ValueError(f'Unexpected ID, duplicate or incorrect model at {key}')
            error = abs(scores.pop(key) - float(row['score']))
            if not math.isfinite(error) or error > fixture['score_abs_tolerance']:
                raise ValueError(f'Score mismatch at {key}')
            maximum = max(maximum, error)
    if scores:
        raise ValueError(f'Missing {len(scores)} scores')
    expected = read_json(FIXTURE / 'expected-alerts.json')
    actual = read_json(response)
    if actual != read_json(directory / 'alerts.json') or len(actual) != fixture['review_count']:
        raise ValueError('HTTP queue differs from saved queue or expected count')
    for offline, online in zip(expected, actual, strict=True):
        if online != dict(offline, model_version=summary['model_version']):
            raise ValueError(f'Investigator record mismatch at rank {offline["rank"]}')
    return {'date': fixture['date'], 'rows': fixture['rows'], 'max_absolute_score_error': maximum,
            'tolerance': fixture['score_abs_tolerance'], 'ordered_reviews_matched': len(actual),
            'explanations_matched': len(actual), 'peak_python_bytes': summary['peak_bytes'],
            'elapsed_seconds': elapsed}


if __name__ == '__main__':
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--store', type=Path, default=ROOT / 'docs' / 'replay-store')
    parser.add_argument('--response', type=Path, default=FIXTURE / 'api-alerts.json')
    parser.add_argument('--elapsed', type=float)
    args = parser.parse_args()
    print(json.dumps(verify(args.store, args.response, args.elapsed), indent=2))
