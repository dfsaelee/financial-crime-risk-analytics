# Financial Crime Risk Analytics

A portfolio project on prioritizing transaction alerts for a bank with limited investigation capacity. It uses IBM's synthetic AML data. A Go API sends each day of payments to a Python model (`flow-v1`), which scores them. The 100 highest-scoring payments are saved as alerts in PostgreSQL, where analysts review them and record decisions. Alerts ask for human review; they are not findings of wrongdoing.

## Requirements

- Go 1.23+
- Python 3.12
- PostgreSQL
- Node 22.13+ (for the UI)

## Setup

```powershell
python -m pip install -r scorer/flow-v1/requirements.txt
createdb queue_demo
```

The trained model (`scorer/flow-v1/model.joblib`) is not in Git. Place the trusted artifact there. Its SHA-256 is checked against `scorer/flow-v1/manifest.json` when scoring runs.

## Run

```powershell
$env:DATABASE_URL = 'postgres://localhost:5432/queue_demo'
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

With the API running and `DATABASE_URL` set:

```powershell
cd web
npm ci
npm run dev
```

Open `http://localhost:5173`. The model evaluation is at `/evaluation` and works without the API.

### Replay a day from the UI

Prepare unlabeled day files from an original IBM transactions CSV, then start the API with `-days`:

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
python -m unittest discover -s web/scripts
cd web
npm ci
npm test
```

The PostgreSQL tests are skipped unless you set `TEST_DATABASE_URL` to a disposable database. `REPLAY_PACKAGE` (the full path of `scorer/flow-v1`) turns on the tests that run the real scorer. See `AGENTS.md` for the full-day parity test.

## Research experiments

The model was chosen through offline experiments in `scripts/`. They need the IBM CSVs in `data/` (download from [Kaggle](https://www.kaggle.com/datasets/ealtman2019/ibm-transactions-for-anti-money-laundering-aml)) and write results to the Git-ignored `docs/` folder.

```powershell
python -m pip install -r requirements-analysis.txt -r requirements-ml.txt
python -m unittest discover -s tests
python scripts/ml_experiment.py
```
