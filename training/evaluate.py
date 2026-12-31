"""Compare the original model, flow-v1 and alternating queues on held-out days."""
import argparse
from pathlib import Path

import joblib
import pandas as pd
from threadpoolctl import threadpool_limits

import train
import inference  # From the shipped scorer; importing train puts it on the path.


def alternate(original, flow):
    """Take turns by rank, starting with the original, and skip repeated payments."""
    ordered = pd.concat([original.reset_index(drop=True), flow.reset_index(drop=True)])
    return ordered.sort_index(kind='stable').drop_duplicates('row').head(inference.CAPACITY)


def pick(day, models):
    """Return each method's queue for one day."""
    base, extra = train.inputs(day)
    queues = {}
    for name, fitted in models.items():
        x = pd.concat([inference.transform(base, fitted['prep']), extra], axis=1)
        queues[name] = inference.rank(day, inference.score(x, fitted['candidate']))
    queues['alternating'] = alternate(queues['original'], queues['flow-v1'])
    return queues


def count(queue, labels):
    """labels maps each row of one day to 0 or 1."""
    return {'found': int(labels.loc[queue.row].sum()), 'reviewed': len(queue),
            'positives': int(labels.sum())}


def rates(found, reviewed, positives):
    """Return precision and recall."""
    return found / reviewed, found / positives if positives else 0.0


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--data', type=Path, required=True)
    parser.add_argument('--models', type=Path, required=True)
    parser.add_argument('--days', nargs='+', required=True)
    args = parser.parse_args()
    # joblib files can run code when loaded, so use only models you trained.
    models = {name: joblib.load(args.models / f'{name}.joblib') for name in ('original', 'flow-v1')}
    wanted = sorted(set(args.days))
    days = train.load_days(args.data, wanted[0], wanted[-1])
    missing = [day for day in wanted if day not in days]
    if missing:
        parser.error(f'No payments on {", ".join(missing)}')

    totals = {}
    for name in wanted:
        day = days.pop(name)
        with threadpool_limits(4):
            queues = pick(day, models)
        labels = day.set_index('row').label  # Joined only after the queues are picked.
        for method, queue in queues.items():
            total = totals.setdefault(method, dict.fromkeys(['found', 'reviewed', 'positives'], 0))
            for key, value in count(queue, labels).items():
                total[key] += value
    for method, total in totals.items():
        precision, recall = rates(**total)
        print(f'{method:<12} found {total["found"]} of {total["reviewed"]}   '
              f'precision {precision:.1%}   recall {recall:.2%}')


if __name__ == '__main__':
    main()
