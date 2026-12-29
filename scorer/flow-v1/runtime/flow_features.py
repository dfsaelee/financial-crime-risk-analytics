"""Additional account, timing, and amount features for flow-v1."""
import numpy as np
import pandas as pd

import base_features as ml


def history(source, target, minute, valid, amount=None):
    """Query prior events by group. Keys encode (group, minute) within one day."""
    keys = source[valid] * 1440 + minute[valid]
    order = np.argsort(keys, kind='stable')
    keys = keys[order]
    query = target * 1440 + minute
    start = np.searchsorted(keys, target * 1440)
    stop = np.searchsorted(keys, query)
    count = stop - start
    if amount is not None:
        running = pd.Series(amount[valid][order].astype('float64')).groupby(
            source[valid][order], sort=False).cumsum().to_numpy()
        total = np.zeros(len(count))
        seen = count > 0
        total[seen] = running[stop[seen] - 1]
        mean = np.divide(total, count, out=np.zeros(len(count)), where=count > 0)
        return count, mean
    recent = stop - np.searchsorted(keys, query - np.minimum(60, minute))
    last = np.full(len(query), 1440, dtype='int64')
    seen = count > 0
    last[seen] = query[seen] - keys[stop[seen] - 1]
    return recent, last


def features(day):
    """Account keys support history lookup only. No row IDs or labels enter the matrix."""
    base = ml.features(day)
    data = day.set_index('row').loc[base.index]
    minute = (data.time.dt.hour * 60 + data.time.dt.minute).to_numpy(dtype='int64')
    valid = base.self_transfer.eq(0).to_numpy()
    sender, recipient = pd.factorize(pd.concat([data.sender, data.recipient]))[0].reshape(2, -1)
    paid, received = data.amount.to_numpy(), data.received.to_numpy()
    currency, receiving = pd.factorize(
        pd.concat([data.currency, data.receiving_currency]))[0].reshape(2, -1)
    width = int(max(currency.max(), receiving.max())) + 1
    payer = sender * width + currency
    payee = recipient * width + receiving
    extra = pd.DataFrame(index=base.index)
    extra['between_banks'] = data.sender.str.partition(':')[0].ne(data.recipient.str.partition(':')[0])
    extra['currency_change'] = currency != receiving
    extra['whole_units'] = paid % 1_000_000 == 0
    extra['hour'] = minute // 60

    for name, source, target in [('sender_in', recipient, sender), ('sender_out', sender, sender),
                                 ('recipient_in', recipient, recipient), ('recipient_out', sender, recipient)]:
        recent, gap = history(source, target, minute, valid)
        extra[name + '_60m'] = np.log1p(recent)
        if name == 'sender_in':
            extra['minutes_since_inbound'] = gap
        if name == 'sender_out':
            extra['minutes_since_outbound'] = gap

    # Exact match keys combine account, currency and integer millionths.
    amounts, codes = np.unique(np.concatenate([paid, received]), return_inverse=True)
    paid_code, received_code = codes.reshape(2, -1)
    payment_key = payer * len(amounts) + paid_code
    receipt_key = payee * len(amounts) + received_code
    for name, source, target, value, current, prior_key, current_key, match in [
        ('vs_sender_paid', payer, payer, paid, paid, payment_key, payment_key, 'sender_paid_repeat'),
        ('vs_recipient_received', payee, payee, received, received,
         receipt_key, receipt_key, 'recipient_received_repeat'),
        ('vs_sender_inbound', payee, payer, received, paid, receipt_key, payment_key, 'sender_inbound_match'),
    ]:
        count, mean = history(source, target, minute, valid, value)
        extra[name] = np.where(count > 0, np.log1p(current) - np.log1p(mean), 0.)
        _, gap = history(prior_key, current_key, minute, valid)
        extra[match] = gap < 1440
    return base, extra.astype('float32')
