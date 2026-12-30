"""Prepare unlabeled day files and their catalog for replay from the UI."""
import argparse
import csv
import hashlib
import json
import os
import re
import shutil
import tempfile
from datetime import date, datetime
from decimal import Decimal
from functools import lru_cache
from pathlib import Path

SOURCE_COLUMNS = ['Timestamp', 'From Bank', 'Account', 'To Bank', 'Account', 'Amount Received',
                  'Receiving Currency', 'Amount Paid', 'Payment Currency', 'Payment Format',
                  'Is Laundering']
COLUMNS = ['row', 'time', 'sender', 'recipient', 'currency', 'amount', 'received',
           'receiving_currency', 'format']


def sha256(path):
    with open(path, 'rb') as file:
        return hashlib.file_digest(file, 'sha256').hexdigest()


@lru_cache(maxsize=None)  # A source has millions of rows but few distinct minutes.
def minute(value):
    return datetime.strptime(value, '%Y/%m/%d %H:%M').strftime('%Y-%m-%d %H:%M')


def millionths(value):
    if not re.fullmatch(r'\d+(\.\d{1,6})?', value, re.ASCII):
        raise ValueError(f'amount {value!r} is not a nonnegative decimal with at most six places')
    result = int(Decimal(value) * 1_000_000)
    if result >= 2**63:
        raise ValueError(f'amount {value!r} is too large')
    return result


def account(bank, number):
    key = f"{bank.lstrip('0') or '0'}:{number}"
    if not bank or not re.fullmatch(r'(0|[1-9][0-9]*):[^:\s]+', key):
        raise ValueError(f'invalid bank {bank!r} or account {number!r}')
    return key


def normalize(row, time, fields):
    (_, from_bank, sender, to_bank, recipient, received, receiving_currency,
     amount, currency, payment_format, _) = fields
    if not all(value.strip() for value in (currency, receiving_currency, payment_format)):
        raise ValueError('empty currency or format')
    return [row, time, account(from_bank, sender), account(to_bank, recipient), currency,
            millionths(amount), millionths(received), receiving_currency, payment_format]


def split_days(source, days, directory):
    """Stream the source into one unlabeled file per day and return each day's row count."""
    counts = dict.fromkeys(days, 0)
    files = {}
    try:
        writers = {}
        for day in days:
            files[day] = open(directory / day, 'w', newline='', encoding='utf-8')
            writers[day] = csv.writer(files[day], lineterminator='\n')
            writers[day].writerow(COLUMNS)
        with open(source, newline='', encoding='utf-8-sig') as file:
            reader = csv.reader(file, strict=True)
            if next(reader, None) != SOURCE_COLUMNS:
                raise ValueError(f'{source}: unknown header')
            for row, fields in enumerate(reader):
                try:
                    if len(fields) != len(SOURCE_COLUMNS):
                        raise ValueError(f'expected {len(SOURCE_COLUMNS)} fields, got {len(fields)}')
                    time = minute(fields[0])
                    day = time[:10]
                    if day in counts:
                        writers[day].writerow(normalize(row, time, fields))
                        counts[day] += 1
                except ValueError as error:
                    raise ValueError(f'{source} line {reader.line_num}: {error}') from None
    finally:
        for file in files.values():
            file.close()
    missing = [day for day, count in counts.items() if not count]
    if missing:
        raise ValueError(f"{source}: no rows for {', '.join(missing)}")
    return counts


def read_catalog(output):
    path = output / 'days.json'
    if not path.exists():
        return []
    return json.loads(path.read_text(encoding='utf-8'))


def publish(output, staging, entries):
    """Move finished day files into place, then merge them into the catalog."""
    catalog = {(entry['source_sha256'], entry['day']): entry for entry in read_catalog(output)}
    for entry in entries:
        os.replace(staging / entry['day'], output / entry['file'])
        catalog[entry['source_sha256'], entry['day']] = entry
    ordered = sorted(catalog.values(), key=lambda entry: (entry['day'], entry['dataset']))
    temporary = staging / 'days.json'
    temporary.write_text(json.dumps(ordered, indent=2) + '\n', encoding='utf-8')
    os.replace(temporary, output / 'days.json')


def entry(dataset, day, source_sha256, rows):
    # The hash keeps two sources that share a dataset name and date in separate files.
    return {'dataset': dataset, 'day': day, 'source_sha256': source_sha256,
            'file': f'{dataset}-{day}-{source_sha256[:12]}.csv', 'rows': rows}


def prepare_source(source, dataset, days, staging):
    days = sorted(set(days))
    for day in days:
        if date.fromisoformat(day).isoformat() != day:
            raise ValueError(f'expected a YYYY-MM-DD day, got {day!r}')
    digest = sha256(source)
    counts = split_days(source, days, staging)
    return [entry(dataset, day, digest, counts[day]) for day in days]


def prepare_fixture(fixture, dataset, staging):
    expected = json.loads((fixture / 'fixture.json').read_text(encoding='utf-8'))
    source = fixture / 'transactions.csv'
    if sha256(source) != expected['sha256']['transactions.csv']:
        raise ValueError(f'{source}: SHA-256 does not match fixture.json')
    shutil.copyfile(source, staging / expected['date'])
    return [entry(dataset, expected['date'], expected['source_sha256'], expected['rows'])]


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    inputs = parser.add_mutually_exclusive_group(required=True)
    inputs.add_argument('--source', type=Path, help='original IBM transactions CSV')
    inputs.add_argument('--fixture', type=Path, help='prepared replay fixture directory')
    parser.add_argument('--dataset', required=True)
    parser.add_argument('--days', nargs='+', help='YYYY-MM-DD, required with --source')
    parser.add_argument('--output', type=Path, required=True)
    args = parser.parse_args(argv)
    if bool(args.source) != bool(args.days):
        parser.error('--days goes with --source, not --fixture')
    # The dataset becomes part of a file name.
    if not re.fullmatch(r'[A-Za-z0-9][A-Za-z0-9._-]*', args.dataset):
        parser.error('--dataset may only contain letters, digits, ".", "_" and "-"')
    try:
        args.output.mkdir(parents=True, exist_ok=True)
        read_catalog(args.output)  # Fail on a damaged catalog before the slow work.
        with tempfile.TemporaryDirectory(dir=args.output, prefix='.tmp-') as temporary:
            staging = Path(temporary)
            if args.source:
                entries = prepare_source(args.source, args.dataset, args.days, staging)
            else:
                entries = prepare_fixture(args.fixture, args.dataset, staging)
            publish(args.output, staging, entries)
    except (OSError, ValueError, KeyError, csv.Error) as error:
        parser.exit(1, f'prepare_days: {error}\n')
    for item in entries:
        print(f"{item['dataset']} {item['day']}: {item['rows']:,} rows -> {args.output / item['file']}")


if __name__ == '__main__':
    main()
