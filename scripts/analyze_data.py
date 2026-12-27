"""Profile HI-Small CSVs with pandas. Run: python scripts/analyze_data.py"""
from collections import Counter
from pathlib import Path
import hashlib
import json
import pandas as pd

ROOT = Path(__file__).resolve().parents[1]
DATA = ROOT / 'data'
OUTPUT = ROOT / 'docs' / 'data-profile.json'
FILES = [DATA / 'HI-Small_Trans.csv', DATA / 'HI-Small_accounts.csv']
CHUNK = 200_000

def digest(path):
    h = hashlib.sha256()
    with path.open('rb') as f:
        for block in iter(lambda: f.read(1024 * 1024), b''):
            h.update(block)
    return h.hexdigest()

def bank(s):
    return s.fillna('').str.lstrip('0').replace('', '0')

def main():
    counts = Counter(); missing = Counter(); values = {k: Counter() for k in ['Receiving Currency', 'Payment Currency', 'Payment Format', 'Is Laundering']}
    pairs = set(); time_counts = Counter(); samples = []; previous = None; first = None; last = None
    for df in pd.read_csv(FILES[0], dtype=str, keep_default_na=False, chunksize=CHUNK):
        df = df.rename(columns={'Account': 'From Account', 'Account.1': 'To Account'})
        counts['rows'] += len(df)
        for col in df: missing[col] += int(df[col].str.strip().eq('').sum())
        for col in values: values[col].update(df[col].value_counts(dropna=False).to_dict())
        for side in ['From', 'To']:
            pairs.update(zip(bank(df[f'{side} Bank']), df[f'{side} Account']))
        t = pd.to_datetime(df['Timestamp'], format='%Y/%m/%d %H:%M', errors='coerce')
        counts['invalid_timestamps'] += int(t.isna().sum())
        counts['out_of_order_adjacent'] += int((t.diff() < pd.Timedelta(0)).sum())
        if previous is not None and len(t) and t.iloc[0] < previous: counts['out_of_order_adjacent'] += 1
        if len(t): previous = t.iloc[-1]
        lo, hi = t.min(), t.max()
        if pd.notna(lo): first = lo if first is None else min(first, lo); last = hi if last is None else max(last, hi)
        time_counts.update(df['Timestamp'].value_counts().to_dict())
        same = (bank(df['From Bank']) == bank(df['To Bank'])) & (df['From Account'] == df['To Account'])
        counts['self_transfers'] += int(same.sum())
        for col in ['Amount Paid', 'Amount Received']:
            n = pd.to_numeric(df[col], errors='coerce')
            counts[col + ' invalid'] += int(n.isna().sum())
            counts[col + ' zero'] += int(n.eq(0).sum())
            counts[col + ' negative'] += int(n.lt(0).sum())
        if len(samples) < 500_000:
            samples.extend(df.loc[~same].head(500_000-len(samples)).to_dict('records'))
    # Illustrative chains from the first 500,000 non-self transactions, sorted by time.
    samples.sort(key=lambda r: r['Timestamp'])
    incoming = {}; chains = []; seen = set()
    for r in samples:
        src = (r['From Bank'].lstrip('0') or '0', r['From Account']); dst = (r['To Bank'].lstrip('0') or '0', r['To Account'])
        prior = incoming.get(src)
        if prior and prior['Timestamp'] < r['Timestamp'] and src not in seen:
            chains.append([prior, r]); seen.add(src)
        if dst not in incoming: incoming[dst] = r
        if len(chains) >= 5: break
    accounts = pd.read_csv(FILES[1], dtype=str, keep_default_na=False)
    account_pairs = set(zip(bank(accounts['Bank ID']), accounts['Account Number']))
    result = {'files': {f.name: {'bytes': f.stat().st_size, 'sha256': digest(f)} for f in FILES}, 'transaction_fields': list(df.columns), 'transaction_counts': dict(counts), 'transaction_missing': dict(missing), 'categories': {k: dict(v) for k,v in values.items()}, 'distinct_transaction_bank_account_pairs': len(pairs), 'transaction_pairs_absent_from_account_file': len(pairs - account_pairs), 'account_file_pairs_absent_from_transactions': len(account_pairs - pairs), 'earliest': str(first), 'latest': str(last), 'timestamp_distinct': len(time_counts), 'timestamp_rows_with_shared_minute': sum(v for v in time_counts.values() if v > 1), 'account_fields': list(accounts.columns), 'account_rows': len(accounts), 'account_missing': {c: int(accounts[c].str.strip().eq('').sum()) for c in accounts}, 'account_duplicate_bank_account': int(pd.DataFrame({'bank': bank(accounts['Bank ID']), 'account': accounts['Account Number']}).duplicated().sum()), 'chain_examples': chains}
    OUTPUT.write_text(json.dumps(result, indent=2), encoding='utf-8')
    print(json.dumps(result, indent=2))

if __name__ == '__main__': main()
