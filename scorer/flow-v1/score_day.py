"""Offline and replay inference for the frozen expanded transaction model."""
import argparse
import ctypes
import hashlib
import json
import os
import platform
import re
import sys
from importlib.metadata import version
from pathlib import Path

import joblib
import numpy as np
import pandas as pd
from threadpoolctl import threadpool_limits

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE / 'runtime'))
import inference
import flow_features as features

VERSION = 'flow-v1'
COLUMNS = ['row', 'time', 'sender', 'recipient', 'currency', 'amount', 'received',
           'receiving_currency', 'format']
POLICY = {'capacity_per_calendar_day': 100, 'carryover': False, 'score_floor': None,
          'order': ['score descending', 'timestamp ascending', 'row ascending']}


def load_package(directory=HERE):
    """The package directory and its manifest must come from a trusted installation."""
    path = Path(directory)
    manifest = json.loads((path / 'manifest.json').read_text(encoding='utf-8'))
    if manifest['version'] != VERSION or manifest['policy'] != POLICY or inference.CAPACITY != 100:
        raise ValueError('Unsupported model version or policy')
    for name, expected in manifest['dependencies'].items():
        if version(name) != expected:
            raise ValueError(f'Expected {name}=={expected}')
    if platform.python_version_tuple()[:2] != ('3', '12'):
        raise ValueError('Expected Python 3.12')
    artifact = path / 'model.joblib'
    with artifact.open('rb') as file:
        digest = hashlib.file_digest(file, 'sha256').hexdigest()
    if digest != manifest['model_sha256']:
        raise ValueError('Model checksum mismatch')
    fitted = joblib.load(artifact)
    model = fitted['candidate']
    if (model['columns'] != manifest['features'] or
            list(model['model'].feature_names_in_) != manifest['features']):
        raise ValueError('Unexpected feature names or order')
    return fitted


def validate(day):
    if day.empty or len(day.columns) != len(COLUMNS) or set(day.columns) != set(COLUMNS):
        raise ValueError('Expected a nonempty label-free transaction table')
    if day.isna().any().any():
        raise ValueError('Missing transaction field')
    for column in ('row', 'amount', 'received'):
        if not pd.api.types.is_integer_dtype(day[column]) or day[column].min() < 0:
            raise ValueError(f'Expected nonnegative integer {column}')
    for column in ('sender', 'recipient'):
        if not day[column].str.fullmatch(r'(?:0|[1-9][0-9]*):[^:\s]+').all():
            raise ValueError(f'Expected normalized bank:account in {column}')
    for column in ('currency', 'receiving_currency', 'format'):
        if day[column].str.strip().eq('').any():
            raise ValueError(f'Empty {column}')
    if not pd.api.types.is_datetime64_any_dtype(day.time):
        day = day.assign(time=pd.to_datetime(day.time, format='%Y-%m-%d %H:%M'))
    if (day.time.dt.tz is not None or day.time.dt.normalize().nunique() != 1
            or not day.time.eq(day.time.dt.floor('min')).all()):
        raise ValueError('Expected one calendar day at minute precision')
    if day.row.duplicated().any():
        day = day.drop_duplicates()
        if day.row.duplicated().any():
            raise ValueError('Conflicting transaction ID')
    return day


def scores(day, fitted):
    """Compute every score with the original prior-minute feature builder."""
    # A stable source order also fixes floating-point summation order for tied minutes.
    base, extra = features.features(day.sort_values('row'))
    x = pd.concat([inference.transform(base, fitted['prep']), extra], axis=1)
    values = inference.score(x, fitted['candidate'])
    return pd.Series(values, index=x.index).loc[day.row].to_numpy(), x, base, extra


def explain(day, fitted, x, base, extra, queue):
    details = day.set_index('row')
    records = []
    for rank, (item, reason) in enumerate(zip(
            queue.itertuples(), inference.explain(x, fitted['candidate'], queue)), 1):
        row = int(item.row)
        transaction = details.loc[row]
        records.append({
            'row': row, 'rank': rank, 'timestamp': str(item.time), 'format': transaction['format'],
            'sender': transaction.sender, 'recipient': transaction.recipient,
            'amount_millionths': int(transaction.amount), 'currency': transaction.currency,
            'score_source': 'flow', 'score': float(item.score), 'model_version': VERSION,
            'earlier_same_day': {key: int(base.at[row, key]) for key in inference.HISTORY},
            'sender_received_last_hour': round(float(np.expm1(extra.at[row, 'sender_in_60m']))),
            'sender_sent_last_hour': round(float(np.expm1(extra.at[row, 'sender_out_60m']))),
            'drivers': reason['drivers'],
        })
    return records


def score_transaction(transaction, prior_history, fitted):
    """Score one event against complete earlier-minute history for the same day.

    An empty history means a cold start. A caller must supply all relevant prior
    events. This helper is for individual queries, not a per-row batch loop.
    """
    day = validate(pd.DataFrame([transaction, *prior_history]))
    if (day.time.iloc[1:] >= day.time.iloc[0]).any():
        raise ValueError('History must precede the transaction minute')
    values, x, base, extra = scores(day, fitted)
    current = day[['row', 'time']].iloc[:1].assign(score=values[:1])
    record = explain(day, fitted, x, base, extra, current)[0]
    del record['rank']
    return record


def score_day(day, fitted):
    day = validate(day)
    values, x, base, extra = scores(day, fitted)
    queue = inference.rank(day, values)
    alerts = explain(day, fitted, x, base, extra, queue)
    return day[['row', 'time']].assign(score=values, model_version=VERSION), alerts


def peak_bytes():
    if os.name != 'nt':
        import resource
        peak = resource.getrusage(resource.RUSAGE_SELF).ru_maxrss
        return peak if sys.platform == 'darwin' else peak * 1024
    class Counters(ctypes.Structure):
        _fields_ = [('cb', ctypes.c_ulong), ('faults', ctypes.c_ulong),
                    ('peak', ctypes.c_size_t), ('other', ctypes.c_size_t * 7)]
    counters = Counters()
    counters.cb = ctypes.sizeof(counters)
    kernel = ctypes.WinDLL('kernel32', use_last_error=True)
    kernel.GetCurrentProcess.restype = ctypes.c_void_p
    kernel.K32GetProcessMemoryInfo.argtypes = [ctypes.c_void_p, ctypes.POINTER(Counters), ctypes.c_ulong]
    if not kernel.K32GetProcessMemoryInfo(kernel.GetCurrentProcess(), ctypes.byref(counters), counters.cb):
        raise ctypes.WinError(ctypes.get_last_error())
    return counters.peak


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--input', type=Path, required=True)
    parser.add_argument('--output', type=Path, required=True)
    parser.add_argument('--day', required=True)
    parser.add_argument('--source-sha256', required=True)
    args = parser.parse_args()
    if not re.fullmatch('[0-9a-f]{64}', args.source_sha256):
        raise ValueError('Expected source SHA-256')
    fitted = load_package()
    day = pd.read_csv(args.input, keep_default_na=False, dtype={
        'row': 'int64', 'amount': 'int64', 'received': 'int64', 'time': str,
        'sender': str, 'recipient': str, 'currency': str, 'receiving_currency': str, 'format': str})
    if not day.time.str.fullmatch(args.day + r' (?:[01]\d|2[0-3]):[0-5]\d').all():
        raise ValueError('Timestamp outside the requested day or invalid precision')
    with threadpool_limits(limits=4):
        scored, alerts = score_day(day, fitted)
    args.output.mkdir(exist_ok=True)
    scored.to_csv(args.output / 'scores.csv', index=False, date_format='%Y-%m-%d %H:%M')
    (args.output / 'alerts.json').write_text(json.dumps(alerts, allow_nan=False), encoding='utf-8')
    print(json.dumps({'rows': len(scored), 'reviews': len(alerts), 'model_version': VERSION,
                      'peak_bytes': peak_bytes()}))


if __name__ == '__main__':
    main()
