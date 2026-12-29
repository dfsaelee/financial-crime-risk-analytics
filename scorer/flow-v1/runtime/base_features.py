"""Same-day account features computed from strictly earlier minutes."""
import pandas as pd


def _prior_counts(events, keys, values):
    """Sum complete earlier minutes and broadcast the same history to all peers."""
    minute_keys = keys + ['time']
    totals = events.groupby(minute_keys, sort=False)[values].sum()
    prior = totals.groupby(level=keys, sort=False).cumsum() - totals
    return events[minute_keys].join(prior, on=minute_keys)[values]


def features(day):
    """Build one row per transaction using current attributes and same-day history."""
    if day['time'].dt.normalize().nunique() != 1:
        raise ValueError('Process exactly one day at a time')
    ordered = day.set_index('row', verify_integrity=True).sort_values('time')
    result = ordered[['amount', 'currency', 'format']].copy()
    result['self_transfer'] = ordered.sender.eq(ordered.recipient).astype('int8')

    # Account codes are local grouping keys only. Self transfers observe history
    # but cannot increase either account's activity or counterparty counts.
    codes, _ = pd.factorize(pd.concat([ordered.sender, ordered.recipient]))
    events = ordered[['time']].copy()
    events['sender'], events['recipient'] = codes.reshape(2, -1)
    events['count'] = 1 - result.self_transfer
    pair = ['sender', 'recipient']
    events['first'] = events['count'] * (~events.duplicated(pair))
    result['prior_pair_count'] = _prior_counts(events, pair, ['count'])['count']

    for side, action, other, counterparties in [
        ('sender', 'sent', 'recipient', 'recipients'),
        ('recipient', 'received', 'sender', 'senders'),
    ]:
        # Add zero-count observations for the opposite endpoint so its history
        # is available even when it has no event in this role in this minute.
        timeline = events[[side, 'time', 'count', 'first']].rename(columns={side: 'account'})
        targets = events[[other, 'time']].rename(columns={other: 'account'}).assign(count=0, first=0)
        combined = pd.concat([timeline, targets], ignore_index=True).sort_values('time')
        history = _prior_counts(combined, ['account'], ['count', 'first']).sort_index()
        result[f'{side}_{action}'] = history['count'].iloc[:len(day)].to_numpy()
        result[f'{side}_{counterparties}'] = history['first'].iloc[:len(day)].to_numpy()
        result[f'{other}_{action}'] = history['count'].iloc[len(day):].to_numpy()
    return result.loc[day.row]
