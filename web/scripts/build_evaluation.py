"""Build the evaluation page's data from the frozen experiment results in docs/.

Run from the repository root: python web/scripts/build_evaluation.py
The output holds counts only; the page calculates rates from them.
"""
import csv
import hashlib
import json
import os
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
DOCS = ROOT / 'docs'
OUTPUT = ROOT / 'web/src/evaluation/results.json'

METRICS = 'final-comparison/metrics.csv'
QUIET_DAYS = 'ml-experiment/test.json'

QUEUES = ['flow', 'alternating', 'reference', 'rules']
GROUPS = {'all': 'all', 'ach': 'ACH', 'nonAch': 'non-ACH'}
DAYS = [f'2022-09-{day:02}' for day in range(7, 17)]
COUNTS = ['transactions', 'positives', 'eligible', 'reviewed', 'found', 'missed']

QUIET_DATES = [f'2022-09-{day:02}' for day in range(9, 19)]
BUSY_DAYS = 2
PERIOD_COUNTS = ['transactions', 'positives', 'reviewed', 'found']


def add(parts, names):
    return {name: sum(part[name] for part in parts) for name in names}


def check_rate(text, numerator, denominator, where):
    if denominator == 0:
        if text:
            raise ValueError(f'{where}: rate {text} is present but its denominator is 0')
        return
    try:
        rate = float(text)
    except ValueError:
        raise ValueError(f'{where}: rate {text!r} is not a number') from None
    # Written as "not <=" so that NaN fails too.
    if not abs(rate - numerator / denominator) <= 1e-12:
        raise ValueError(f'{where}: rate {text} does not match {numerator}/{denominator}')


def read_metrics(raw):
    """Return checked counts keyed by (period, queue, group)."""
    reader = csv.DictReader(raw.decode('utf-8').splitlines())
    missing = {'period', 'model', 'group', 'precision', 'recall', *COUNTS} - set(reader.fieldnames or [])
    if missing:
        raise ValueError(f'{METRICS}: missing columns {sorted(missing)}')
    rows = list(reader)

    expected = {(p, q, g) for p in ['all', *DAYS] for q in QUEUES for g in GROUPS.values()}
    keys = [(row['period'], row['model'], row['group']) for row in rows]
    if len(keys) != len(expected) or set(keys) != expected:
        raise ValueError(f'{METRICS}: expected {len(expected)} rows, one per period, queue and group; '
                         f'got {len(keys)} rows, {len(expected & set(keys))} of them distinct and expected')

    metrics = {}
    for key, row in zip(keys, rows):
        where = f'{METRICS} {"/".join(key)}'
        for name in COUNTS:
            if not (row[name] or '').isdecimal():
                raise ValueError(f'{where}: {name} is not a whole number: {row[name]!r}')
        counts = {name: int(row[name]) for name in COUNTS}
        if counts['found'] + counts['missed'] != counts['positives']:
            raise ValueError(f'{where}: found + missed does not equal positives')
        check_rate(row['precision'], counts['found'], counts['reviewed'], f'{where} precision')
        check_rate(row['recall'], counts['found'], counts['positives'], f'{where} recall')
        metrics[key] = counts
    return metrics


def check_totals(metrics):
    for queue in QUEUES:
        for group in GROUPS.values():
            if add([metrics[day, queue, group] for day in DAYS], COUNTS) != metrics['all', queue, group]:
                raise ValueError(f'{METRICS} {queue}/{group}: the ten days do not add up to all')
        for period in ['all', *DAYS]:
            parts = [metrics[period, queue, 'ACH'], metrics[period, queue, 'non-ACH']]
            if add(parts, COUNTS) != metrics[period, queue, 'all']:
                raise ValueError(f'{METRICS} {period}/{queue}: ACH + non-ACH does not equal all')
    for (period, queue, group), counts in metrics.items():
        for name in ['transactions', 'positives']:
            if counts[name] != metrics[period, QUEUES[0], group][name]:
                raise ValueError(f'{METRICS} {period}/{group}: queues disagree on {name}')


def read_quiet_days(raw):
    try:
        boosted = json.loads(raw)['boosted']
        daily = [{name: day[name] for name in ['date', *PERIOD_COUNTS]} for day in boosted['daily']]
        totals = {name: boosted[name] for name in PERIOD_COUNTS}
    except (KeyError, TypeError) as error:
        raise ValueError(f'{QUIET_DAYS}: unexpected structure ({error!r})') from None
    if [day['date'] for day in daily] != QUIET_DATES:
        raise ValueError(f'{QUIET_DAYS}: expected days {QUIET_DATES[0]} to {QUIET_DATES[-1]} in order')
    if add(daily, PERIOD_COUNTS) != totals:
        raise ValueError(f'{QUIET_DAYS}: the days do not add up to the boosted totals')
    return {
        'all': totals,
        'busy': add(daily[:BUSY_DAYS], PERIOD_COUNTS),
        'quiet': add(daily[BUSY_DAYS:], PERIOD_COUNTS),
    }


def build(docs):
    raw = {file: (docs / file).read_bytes() for file in [METRICS, QUIET_DAYS]}
    metrics = read_metrics(raw[METRICS])
    check_totals(metrics)
    return {
        'sources': [{'file': file, 'sha256': hashlib.sha256(data).hexdigest()} for file, data in raw.items()],
        'dataset': 'HI-Medium',
        'firstDay': DAYS[0],
        'lastDay': DAYS[-1],
        'reviewsPerDay': 100,
        'queues': [{
            'id': queue,
            **{key: metrics['all', queue, group] for key, group in GROUPS.items()},
            'days': [{'day': day, **metrics[day, queue, 'all']} for day in DAYS],
        } for queue in QUEUES],
        'quietDays': read_quiet_days(raw[QUIET_DAYS]),
    }


def write_json(path, value):
    """Replace the file in one step, so a failure never leaves it half written."""
    temporary = path.with_name(path.name + '.tmp')
    try:
        temporary.write_text(json.dumps(value, indent=2, sort_keys=True) + '\n', encoding='utf-8', newline='\n')
        os.replace(temporary, path)
    finally:
        temporary.unlink(missing_ok=True)


def main(docs=DOCS, output=OUTPUT):
    try:
        write_json(output, build(docs))
    except (OSError, ValueError) as error:
        sys.exit(f'Evaluation data not written: {error}')
    print(f'Wrote {output}')


if __name__ == '__main__':
    main()
