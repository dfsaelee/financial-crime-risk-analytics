# AGENTS.md

## Project overview

This project explores transaction monitoring and investigation workflows using synthetic financial data. The application uses Go for the API and workflow (`cmd/`, `internal/`), PostgreSQL for persistence, React and TypeScript for the interface (`web/`), and Python for model scoring (`scorer/`). `training/` holds a shorter version of the code that trained and compared the models; the other offline experiments are not in the repository.

The implementation plan may be available at `docs/application-implementation-plan.md`. Both `docs/` and `data/` are Git-ignored and may be missing in another checkout.

## Setup and tests

From the repository root, in a Python 3.12 virtual environment (see `README.md`):

```powershell
python -m pip install -r scorer/flow-v1/requirements.txt
python -m unittest discover -s scorer/tests
```

For the Go API, scorer tests, and PostgreSQL integration tests (Go 1.23+, PostgreSQL with a disposable test database where your role can create schemas):

```powershell
$env:REPLAY_PACKAGE = (Resolve-Path scorer/flow-v1).Path
createdb -U USER queue_test
$env:TEST_DATABASE_URL = 'postgres://USER:PASSWORD@localhost:5432/queue_test'
go vet ./...
go test -count=1 -v ./internal/replay ./internal/store
go test -count=1 -v ./cmd/replay
python -m unittest discover -s scorer/tests
```

Replace `USER` and `PASSWORD`. Without `TEST_DATABASE_URL` or `REPLAY_PACKAGE`, the respective integration tests skip. `REPLAY_PACKAGE` tests run the real scorer, so they need the Git-ignored `scorer/flow-v1/model.joblib`. If Python scorer dependencies are installed in `docs/ml-deps`, set `PYTHONPATH` to that directory. To also run the 830,143-row September 11 parity test against PostgreSQL (needs the Git-ignored `docs/replay-fixture`), set `$env:FULL_FIXTURE = '1'` and run `go test -count=1 -timeout 20m -v -run TestPostgresFullFixtureParity ./internal/replay`.

For the UI (Node 22.13+):

```powershell
cd web
npm ci
npm test
npm run typecheck
npm run lint
npm run build
cd ..
```

Prepared days for the replay page live in Git-ignored `data/replay-days`; `scorer/prepare_days.py` builds them without the label column.

To test the training code, run `python -m unittest discover -s training` from the repository root. It uses made-up rows and needs no dataset.

The evaluation page reads `web/src/evaluation/results.json`, which is generated from frozen results in `docs/`. Don't edit it by hand. From the repository root, rebuild it with `python web/scripts/build_evaluation.py` and test the generator with `python -m unittest discover -s web/scripts`.

See `README.md` for API startup and dataset requirements.

## Code conventions

- Inspect the relevant code and preserve existing work. Keep changes focused and follow established conventions.
- Prefer clear names and straightforward code. Comments should explain non-obvious decisions or constraints, not narrate the code. Avoid filler, speculative features, and unnecessary dependencies or infrastructure.
- Validate inputs and handle errors explicitly. Test meaningful behavior, failure cases, and integration boundaries. Report what was checked and any limitations.
- When changing Go backend code, explain the request flow and important Go concepts in plain language. The owner understands APIs and frontend development but is learning Go.

## Data and evaluation

- The data and labels are synthetic. Alerts request human review; model scores are prioritization signals, not proven probabilities.
- Keep labels out of scoring and investigation views. Preserve chronological feature semantics and avoid future-data leakage. Describe evaluation periods, review capacity, and limitations accurately.
- Keep detailed working notes and bulky generated outputs in ignored `docs/`, and datasets in ignored `data/`. Keep public documentation concise and grounded in verified results.

## Workflow

- For substantial implementation tasks, when delegation is available and authorized, the main thread may delegate to one builder at a time, then independently review and test the work. Handle small tasks directly.
- Use conventional commit messages when asked to commit. Do not create commits unless requested.
