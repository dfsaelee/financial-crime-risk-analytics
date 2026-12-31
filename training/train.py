"""Train the original model and flow-v1 on September 1-6 of IBM's HI-Small file."""
import argparse
import json
import sys
from pathlib import Path

import joblib
import numpy as np
import pandas as pd
from sklearn.ensemble import HistGradientBoostingClassifier
from threadpoolctl import threadpool_limits

PACKAGE = Path(__file__).resolve().parents[1] / 'scorer' / 'flow-v1'
sys.path.insert(0, str(PACKAGE / 'runtime'))
import flow_features
import inference


def millionths(values):
    """Parse amount text into exact integer millionths, never through floats."""
    if not values.str.fullmatch(r'\d+(\.\d{1,6})?').all():
        raise ValueError('Amounts must be nonnegative with at most six decimal places')
    parts = values.str.partition('.')
    fraction = parts[2].str.pad(6, side='right', fillchar='0')
    return parts[0].astype('int64') * 1_000_000 + fraction.astype('int64')


def accounts(bank, number):
    return bank.str.lstrip('0').replace('', '0') + ':' + number


def load_days(path, first, last):
    """Return {day: table} for the days from first to last, both included."""
    start, end = pd.Timestamp(first), pd.Timestamp(last) + pd.Timedelta(days=1)
    pieces = []
    for chunk in pd.read_csv(path, dtype=str, keep_default_na=False, chunksize=250_000):
        time = pd.to_datetime(chunk['Timestamp'], format='%Y/%m/%d %H:%M')
        keep = (time >= start) & (time < end)
        if not keep.any():
            continue
        chunk = chunk[keep]
        if not chunk['Is Laundering'].isin(['0', '1']).all():
            raise ValueError('Labels must be 0 or 1')
        pieces.append(pd.DataFrame({
            'row': chunk.index,  # Zero-based line in the whole file; it continues across chunks.
            'time': time[keep],
            'sender': accounts(chunk['From Bank'], chunk['Account']),
            # pandas renames the second Account column.
            'recipient': accounts(chunk['To Bank'], chunk['Account.1']),
            'currency': chunk['Payment Currency'],
            'amount': millionths(chunk['Amount Paid']),
            'received': millionths(chunk['Amount Received']),
            'receiving_currency': chunk['Receiving Currency'],
            'format': chunk['Payment Format'],
            'label': chunk['Is Laundering'].astype('int8'),
        }))
    if not pieces:
        raise ValueError(f'No payments from {first} to {last}')
    # Row order matters: the trees sample rows when they bin the inputs.
    table = pd.concat(pieces).sort_values(['time', 'row'], ignore_index=True)
    return {str(day.date()): group for day, group in table.groupby(table.time.dt.normalize())}


def inputs(day):
    """Features for one day. The label is dropped before they are built."""
    base, extra = flow_features.features(day.drop(columns='label'))
    # The shipped model's column order differs from the order the feature code emits.
    manifest = json.loads((PACKAGE / 'manifest.json').read_text(encoding='utf-8'))
    return base, extra[[name for name in manifest['features'] if name in extra]]


def fit(x, y):
    model = HistGradientBoostingClassifier(
        class_weight='balanced', max_iter=60, max_leaf_nodes=15, min_samples_leaf=100,
        learning_rate=0.1, l2_regularization=1, early_stopping=False, random_state=42)
    model.fit(x, y)
    return {'columns': list(x.columns), 'scaler': None, 'model': model}


def train(days):
    """Fit both models on the given days, emptying the dict to save memory."""
    bases, extras, labels = [], [], []
    for name in sorted(days):
        day = days.pop(name)
        print(f'Building inputs for {name}', flush=True)
        base, extra = inputs(day)
        bases.append(base)
        extras.append(extra)
        labels.append(day.label.to_numpy())
        del day
    base, extra, y = pd.concat(bases), pd.concat(extras), np.concatenate(labels)
    del bases, extras
    prep = {
        'formats': sorted(base['format'].unique()),
        'amounts': {currency: np.sort(group.to_numpy())
                    for currency, group in base.groupby('currency')['amount']},
    }
    x = inference.transform(base, prep)
    del base
    with threadpool_limits(4):
        print('Fitting the original model', flush=True)
        original = fit(x, y)
        x = pd.concat([x, extra], axis=1)
        del extra
        print('Fitting flow-v1', flush=True)
        flow = fit(x, y)
    return {name: {'candidate': candidate, 'prep': prep}
            for name, candidate in [('original', original), ('flow-v1', flow)]}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--data', type=Path, required=True)
    parser.add_argument('--output', type=Path, required=True)
    args = parser.parse_args()
    if args.output.resolve().is_relative_to(PACKAGE):
        parser.error('--output must not be inside scorer/flow-v1')
    args.output.mkdir(parents=True, exist_ok=True)
    models = train(load_days(args.data, '2022-09-01', '2022-09-06'))
    for name, fitted in models.items():
        joblib.dump(fitted, args.output / f'{name}.joblib')
    print(f'Saved {len(models)} models to {args.output}')


if __name__ == '__main__':
    main()
