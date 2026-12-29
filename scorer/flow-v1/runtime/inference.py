"""Frozen preprocessing, scoring, daily ranking, and local model indicators."""
import numpy as np
import pandas as pd


CAPACITY = 100
HISTORY = ['sender_sent', 'sender_received', 'recipient_received', 'recipient_sent',
           'sender_recipients', 'recipient_senders', 'prior_pair_count']


def transform(raw, prep):
    """No mixed-currency comparisons. Unseen currencies get neutral values and a flag."""
    amount = raw['amount'].to_numpy()
    currency = raw['currency'].to_numpy()
    result = pd.DataFrame(index=raw.index)
    result['amount_percentile'] = np.full(len(raw), 0.5, dtype='float32')
    result['log_amount_vs_median'] = np.zeros(len(raw), dtype='float32')
    result['unknown_currency'] = np.ones(len(raw), dtype='float32')
    for code, sample in prep['amounts'].items():
        mask = currency == code
        result.loc[mask, 'amount_percentile'] = (np.searchsorted(sample, amount[mask], side='right') / len(sample)).astype('float32')
        relative = np.log1p(amount[mask]) - np.log1p(np.median(sample))
        result.loc[mask, 'log_amount_vs_median'] = relative.astype('float32')
        result.loc[mask, 'unknown_currency'] = 0
    result['self_transfer'] = raw['self_transfer'].astype('float32')
    for name in prep['formats']:
        result[f'format_{name}'] = raw['format'].eq(name).astype('float32')
    for name in HISTORY:
        result[name] = np.log1p(raw[name].to_numpy(dtype='float32'))
    return result


def score(x, candidate):
    matrix = x[candidate['columns']]
    if candidate['scaler'] is not None:
        matrix = candidate['scaler'].transform(matrix)
    scores = candidate['model'].predict_proba(matrix)[:, 1]
    if not np.isfinite(scores).all():
        raise ValueError('Invalid risk score')
    return scores


def rank(rows, scores, floor=None):
    """Select distinct transactions within one day. No label reaches this function."""
    if rows.row.duplicated().any() or rows.time.dt.normalize().nunique() != 1:
        raise ValueError('Expected distinct rows from a single day')
    queue = rows[['row', 'time']].assign(score=scores)
    if floor is not None:
        queue = queue.loc[queue.score >= floor]
    return queue.sort_values(['score', 'time', 'row'], ascending=[False, True, True]).head(CAPACITY)


def explain(x, candidate, selected):
    """Explain only selected rows, without using evaluation labels."""
    subset = x.loc[selected.row, candidate['columns']]
    model = candidate['model']
    if candidate['scaler'] is not None:
        matrix = candidate['scaler'].transform(subset)
        effects = matrix * model.coef_[0]
    else:
        # A local perturbation, not an additive or causal attribution.
        reference = subset.copy()
        reference['amount_percentile'] = 0.5
        reference.loc[:, reference.columns != 'amount_percentile'] = 0
        effects = np.zeros_like(subset.to_numpy())
        actual = model.decision_function(subset)
        for i, column in enumerate(subset.columns):
            modified = subset.copy()
            modified[column] = reference[column]
            effects[:, i] = actual - model.decision_function(modified)
    reasons = []
    for row, values in zip(subset.index, effects):
        order = np.argsort(-values, kind='stable')
        reasons.append({
            'row': int(row),
            'drivers': [{'feature': subset.columns[i], 'value': float(subset.loc[row].iloc[i]),
                         'log_odds_effect': float(values[i])} for i in order[:3] if values[i] > 0],
        })
    return reasons
