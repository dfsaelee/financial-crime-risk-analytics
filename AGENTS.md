# AGENTS.md

## Project overview

This project explores transaction monitoring and investigation workflows using synthetic financial data. The current repository contains Python experiments and tests. The planned application uses Go for the API and workflow, PostgreSQL for persistence, React and TypeScript for the interface, and Python for model scoring.

The implementation plan may be available at `docs/application-implementation-plan.md`. Both `docs/` and `data/` are Git-ignored and may be missing in another checkout.

## Setup and tests

From the repository root, using Python 3.12:

```sh
python -m pip install -r requirements-ml.txt
python -m unittest discover -s tests
```

See `README.md` for experiment commands and dataset requirements. Full experiments can require substantial memory and disk; do not run them unnecessarily. Add application setup and test commands here when those components exist.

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
