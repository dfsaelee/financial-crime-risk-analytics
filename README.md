# Financial Crime Risk Analytics

A portfolio project exploring how a hypothetical bank can prioritize transaction alerts when investigation capacity is limited. It uses IBM synthetic AML data; alerts are signals for review, not findings of wrongdoing.

## Run the local review queue

Use Go 1.23+, Python 3.12 and a running local PostgreSQL instance. From the project root in PowerShell, create a dedicated database once. Set the connection URL for your local role. The API applies the [initial schema](internal/store/migrations/001_queue.sql) on startup.

```powershell
python -m pip install -r scorer/flow-v1/requirements.txt
if (!(Test-Path scorer/flow-v1/model.joblib)) {
    Copy-Item docs/model-packages/flow-v1/model.joblib scorer/flow-v1/model.joblib
}
createdb queue_demo
$env:DATABASE_URL = 'postgres://localhost:5432/queue_demo'
go run ./cmd/replay -package scorer/flow-v1 -store data/replay-store
```

The model is a trusted local artifact, excluded from Git. The copy command works with this workspace's existing model; a fresh checkout needs that exact artifact from a trusted source. Its SHA-256 is recorded in `scorer/flow-v1/manifest.json` and checked before loading.

In another terminal, replay the small synthetic example and inspect an alert.

```powershell
$source = (Get-FileHash scorer/example-day.csv -Algorithm SHA256).Hash.ToLowerInvariant()
$headers = @{ 'X-Source-SHA256' = $source; 'X-Transaction-Day' = '2022-09-11' }
Invoke-RestMethod -Method Post -Uri http://127.0.0.1:8080/replay -Headers $headers -ContentType 'text/csv' -InFile scorer/example-day.csv
$base = 'http://127.0.0.1:8080'
$page = Invoke-RestMethod "$base/alerts?day=2022-09-11&status=open&limit=50&offset=0"
$page.items
$alert = "$base/alerts/$($page.items[0].id)"
Invoke-RestMethod $alert
Invoke-RestMethod -Method Post -Uri "$alert/decisions" -ContentType 'application/json' -Body '{"action":"review","note":"Checked earlier payments."}'
Invoke-RestMethod $alert
```

The [example CSV](scorer/example-day.csv) shows the required columns. Send one complete day without simulator labels. Use the original file's SHA-256 and zero-based row IDs, normalized `bank:account` keys and integer millionths for amounts. The example is a toy day. The API binds to loopback and uses the demo actor `local-demo`.

At day close, Go validates the Python scores and publishes up to 100 distinct alerts in one database transaction. Ranking uses descending score, then timestamp and row ascending. Unselected candidates expire from this simulation. Their legitimacy remains unknown. Earlier open alerts stay available. A repeated day with the same transactions returns `retry_cached: true` and preserves decisions. Conflicting content returns HTTP 409.

- `GET /alerts` returns `items` and `total`, newest day first and then by rank. Day and status are optional. The default limit is 50, maximum 100. The original request with both replay headers returns the ranked array for that source and day.
- `GET /alerts/{id}` shows the payment, score, prior activity, model indicators and ordered decision history. Use the alert ID from the list.
- `POST /alerts/{id}/decisions` requires an action and a note of 1–2,000 characters. From `open`, use `review`, `dismiss` or `escalate`. From `reviewed`, use `dismiss` or `escalate`. The resulting `dismissed` and `escalated` states are final. Invalid transitions return 409, malformed requests 400 and missing alerts 404. Decisions have server-generated UTC timestamps.

With `DATABASE_URL` unset, the original file-backed replay and header-based queue remain available for verification. With the local, Git-ignored September 11 fixture and replay outputs, run `python scorer/verify_replay.py`. It checks every source row against the offline scores and compares the complete ordered investigator records. The PostgreSQL run matched all 830,143 scores exactly and all 100 explanations.

To run the checks, set `TEST_DATABASE_URL` to a disposable PostgreSQL database where your role can create schemas. Set `REPLAY_PACKAGE` to the trusted scorer directory. Without those variables the respective integration tests skip.

```powershell
createdb queue_test
$env:TEST_DATABASE_URL = 'postgres://localhost:5432/queue_test'
$env:REPLAY_PACKAGE = (Resolve-Path scorer/flow-v1).Path
go test -count=1 ./...
python -m unittest discover -s scorer/tests
```

The research commands below use local experiment files and data that may not be present in a minimal API checkout.

## Run the rule experiments

Install `requirements-analysis.txt` and place `HI-Small_Trans.csv` in `data/`, then run from the repository root:

```powershell
python -m unittest discover -s tests
python scripts/large_transaction.py
python scripts/backlog_experiment.py
```

To run the follow-up trickle-down development search and its comparison with the previously inspected later period:

```powershell
python scripts/trickle_optimization.py
```

The selection, detailed results, and methodology are written under ignored `docs/trickle-optimization-round2/`; earlier outputs are preserved.

## Rank transactions for review

With Python 3.12 and the same transaction CSV, run from the project root.

```powershell
python -m pip install -r requirements-ml.txt
python -m unittest discover -s tests
python scripts/ml_experiment.py
```

The experiment trains on September 1–6, 2022, selects on September 7–8 and evaluates the frozen candidate on September 9–18. The later period was previously inspected, so the results are exploratory. Detailed findings and model artifacts go to ignored `docs/ml-experiment/`.

At up to 100 reviews per day, the selected boosted trees found **496 of 1,611** synthetic positives in 726 reviews. Reviewing transactions oldest first found 313 in the same 726 slots. Both queues expired unreviewed transactions daily. The last eight days contributed 442 of the model's hits from just 1,108 transactions. On September 9–10, the model found 54 of 956 positives in 200 reviews.

## Test the effect of payment format

Run `python scripts/payment_comparison.py` with the original frozen model and review files in `docs/ml-experiment/`. The script verifies the artifact hash and writes the comparison under ignored `docs/payment-comparison/`.

Removing the seven payment-format indicators reduced September 9–10 detection from 54 to 23 positives in 200 reviews. The refit reviewed 78 non-ACH payments and found no positives among them. Both rankings missed all 122 non-ACH positives on those days.

## Compare a non-ACH specialist on LI-Small

With the frozen model, HI-Small training CSV and [IBM LI-Small transactions](https://www.kaggle.com/datasets/ealtman2019/ibm-transactions-for-anti-money-laundering-aml), run `python scripts/non_ach_experiment.py data/LI-Small_Trans.csv`. Results go to ignored `docs/non-ach-experiment/`.

Across ten mixed-format days, reserving 20 of 100 daily slots for the specialist gained two Bitcoin positives and lost eight ACH positives. The frozen ranking found 58 of 3,431 positives in 1,000 reviews, compared with 52 for the hybrid.

## Compare transaction rankings over time

With the original frozen model and HI-Small CSV, run `python scripts/priority_search.py --output docs/priority-search-reproduction` using a new output directory. This fits two chronological development splits, freezes the selection and runs one exploratory replay.

The development comparison favored alternating the original and expanded rankings. At 100 reviews per day, this found 170 of 2,038 positives in 400 development reviews versus 101 for the original. On the previously inspected September 9–10 period it found 96 of 956 positives in 200 reviews versus 54. All 200 were ACH payments. The expanded model alone found 107 on those days.

## Final comparison on HI-Medium

**Use the expanded model with amount history for the simulation.** On September 7–16, 2022, each approach used 1,000 reviews. The expanded model found 740 of 21,933 synthetic positives (74% precision, 3.37% recall), alternating found 438, the original found 219 and the shared FIFO rule queue found one. All model reviews were ACH. The expanded model missed all 2,862 non-ACH positives.

With all three transaction CSVs and the original and priority-search frozen artifacts, run `python scripts/prepare_final_comparison.py` then `python scripts/final_comparison.py` in a clean checkout. Results go to ignored `docs/final-comparison/`.
