# Financial Crime Risk Analytics

A portfolio project on prioritizing transaction alerts for a bank with limited investigation capacity. It uses IBM's synthetic AML data. A Go API sends each day of payments to a Python model (`flow-v1`), which scores them. The 100 highest-scoring payments are saved as alerts in PostgreSQL, where analysts review them and record decisions. Alerts ask for human review; they are not findings of wrongdoing.

![Alert queue for September 11, 2022, ranked by model score. The top three alerts are escalated, reviewed and dismissed; the rest are open.](assets/queue.png)

## How it works

CSV day → Go API → Python scorer → PostgreSQL → React

## Results

This offline test covers HI-Medium, September 7–16, 2022: 18,886,754 payments, with 100 reviews a day for 10 days. The model was trained on a different file, HI-Small. A synthetic positive is a payment the simulator marked as a target case.

| Queue | Found in 1,000 reviews | Precision | Recall |
|---|---:|---:|---:|
| flow-v1 (selected) | 740 | 74.0% | 3.37% |
| Alternating models | 438 | 43.8% | 2.00% |
| Original model | 219 | 21.9% | 1.00% |
| Shared rules, first in first out | 1 | 0.1% | 0.0046% |

Alternating models takes turns between the `flow-v1` and Original model rankings. Shared rules could choose only from the 1,838,611 payments that triggered a rule.

Limits:

- The data is synthetic and comes from one simulator. Results on real payments are unknown.
- All `flow-v1` reviews were ACH payments.
- All 2,862 non-ACH synthetic positives went unreviewed.
- 1,000 reviews could reach at most 4.56% of the 21,933 synthetic positives.

The page at `/evaluation` explains how the model was chosen.

![Evaluation page: a short write-up with a table comparing the four queues. flow-v1 found 740 at 74.0% precision and 3.37% recall.](assets/evaluation.png)

## Requirements

- Go 1.23+
- Python 3.12
- PostgreSQL, with `createdb` on your `PATH`
- Node 22.13+ (for the UI)

Commands are for PowerShell. Run them from the repository root.

Two files are not in the repository: the trained model (`model.joblib`) and the IBM transaction data. Without them, the evaluation page and most tests work, but you can't score a day. Scoring the example day needs only the model. Preparing other days also needs the data. `training/train.py` can rebuild the model from the data, but the scorer accepts only the original file, whose SHA-256 is in `scorer/flow-v1/manifest.json`.

## Setup

```powershell
python -m venv .venv
.\.venv\Scripts\Activate.ps1
python -m pip install -r scorer/flow-v1/requirements.txt
createdb -U USER queue_demo
```

Replace `USER` with your PostgreSQL user. `python` must be Python 3.12. If it is another version, create the environment with `py -3.12 -m venv .venv`. If PowerShell blocks the activation script or `npm`, run `Set-ExecutionPolicy -Scope Process RemoteSigned` first in that terminal.

To score, place the trusted model at `scorer/flow-v1/model.joblib`. When scoring runs, its SHA-256 and the installed package versions are checked against `scorer/flow-v1/manifest.json`.

## Run

Start the API from the terminal with the activated environment, because it runs `python` from `PATH`. In a new terminal, activate the environment and set `DATABASE_URL` again. Replace `USER` and `PASSWORD`, and percent-encode any special characters in them (`@` becomes `%40`).

```powershell
$env:DATABASE_URL = 'postgres://USER:PASSWORD@localhost:5432/queue_demo'
go run ./cmd/replay -package scorer/flow-v1 -store data/replay-store
```

The API listens on `127.0.0.1:8080` and creates its tables on first start. If `DATABASE_URL` is unset, it saves results to files instead of the database.

In another terminal, replay the example day and review an alert:

```powershell
$base = 'http://127.0.0.1:8080'
$source = (Get-FileHash scorer/example-day.csv -Algorithm SHA256).Hash.ToLowerInvariant()
$headers = @{ 'X-Source-SHA256' = $source; 'X-Transaction-Day' = '2022-09-11' }
Invoke-RestMethod -Method Post -Uri "$base/replay" -Headers $headers -ContentType 'text/csv' -InFile scorer/example-day.csv

$page = Invoke-RestMethod "$base/alerts?day=2022-09-11&status=open"
$alert = "$base/alerts/$($page.items[0].id)"
Invoke-RestMethod -Method Post -Uri "$alert/decisions" -ContentType 'application/json' -Body '{"action":"review","note":"Checked earlier payments."}'
Invoke-RestMethod $alert
```

## Run the UI

With the API running against a database, in another terminal:

```powershell
cd web
npm ci
npm run dev
```

Open `http://localhost:5173`. The model evaluation is at `/evaluation` and works without the API.

### Replay a day from the UI

Download `HI-Small_Trans.csv` from [Kaggle](https://www.kaggle.com/datasets/ealtman2019/ibm-transactions-for-anti-money-laundering-aml) and place it in `data/` (create the folder if needed). Stop the running API with Ctrl+C. Then, in the same terminal, prepare unlabeled day files and start the API with `-days`:

```powershell
python scorer/prepare_days.py --source data/HI-Small_Trans.csv --dataset HI-Small --days 2022-09-09 2022-09-10 --output data/replay-days
go run ./cmd/replay -package scorer/flow-v1 -store data/replay-store -days data/replay-days
```

Open `http://localhost:5173/replay` and choose a day. A completed day can't be scored again; use a new database to start over.

## API

| Endpoint | Purpose |
|---|---|
| `POST /replay` | Score one complete day (CSV, same columns as `scorer/example-day.csv`). Requires the `X-Source-SHA256` and `X-Transaction-Day` headers. Resending the same day returns the saved result. |
| `GET /days` | List the prepared days and their status. |
| `POST /days/replay` | Start scoring a prepared day in the background. JSON body: `day` and `source_sha256`. |
| `GET /alerts` | List alerts. Optional `day`, `status`, `limit`, `offset`. |
| `GET /alerts/{id}` | Alert details, context and decision history. |
| `POST /alerts/{id}/decisions` | Record `review`, `dismiss` or `escalate` with a note. |

## Tests

```powershell
go vet ./...
go test ./...
python -m unittest discover -s scorer/tests
python -m unittest discover -s training
python -m unittest discover -s web/scripts
cd web
npm ci
npm test
cd ..
```

Run these in the activated environment. The PostgreSQL tests are skipped unless you set `TEST_DATABASE_URL` to a disposable database:

```powershell
createdb -U USER queue_test
$env:TEST_DATABASE_URL = 'postgres://USER:PASSWORD@localhost:5432/queue_test'
go test -count=1 ./...
```

`REPLAY_PACKAGE` turns on the tests that run the real scorer. They need `model.joblib`:

```powershell
$env:REPLAY_PACKAGE = (Resolve-Path scorer/flow-v1).Path
go test -count=1 ./...
```

See `AGENTS.md` for the full-day parity test.

## Training

[`training/`](training/README.md) has the code that trains `flow-v1` and compares it with the other model queues.
It needs `HI-Small_Trans.csv`, which is not in the repository.
