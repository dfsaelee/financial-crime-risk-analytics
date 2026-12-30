// Package store publishes complete days and records investigator decisions in PostgreSQL.
package store

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed queue.sql
var schema string

const (
	// Single-arg schema lock; two-arg (sourceLockClass, sourceKey) locks use a separate PostgreSQL namespace.
	schemaLockID    int64 = 720013
	sourceLockClass int32 = 720014
)

var (
	ErrConflict    = errors.New("conflicting replay or decision")
	ErrRowConflict = errors.New("source row already processed on another day")
	ErrNotFound    = errors.New("alert or replay not found")
	ErrOldSchema   = errors.New("database has the old full-day schema (transactions/scores); drop and recreate it, then replay")
)

type Store struct {
	pool *pgxpool.Pool
}

func Open(ctx context.Context, url string) (*Store, error) {
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, err
	}
	// Serialize schema initialization if two local servers start at once.
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", schemaLockID); err != nil {
			return err
		}
		// CREATE TABLE IF NOT EXISTS would keep an old alerts table without the payment columns.
		old, err := hasOldSchema(ctx, tx)
		if err != nil {
			return err
		}
		if old {
			return ErrOldSchema
		}
		_, err = tx.Exec(ctx, schema)
		return err
	})
	if err != nil {
		pool.Close()
		return nil, fmt.Errorf("initialize review schema: %w", err)
	}
	return &Store{pool: pool}, nil
}

func hasOldSchema(ctx context.Context, tx pgx.Tx) (bool, error) {
	for _, table := range []string{"transactions", "scores"} {
		exists, err := relationExists(ctx, tx, table)
		if err != nil || exists {
			return exists, err
		}
	}
	hasAlerts, err := relationExists(ctx, tx, "alerts")
	if err != nil || !hasAlerts {
		return false, err
	}
	var cols int
	err = tx.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name = 'alerts'
		  AND column_name IN ('score', 'received')`).Scan(&cols)
	return cols < 2, err
}

func relationExists(ctx context.Context, tx pgx.Tx, name string) (bool, error) {
	var exists bool
	err := tx.QueryRow(ctx, "SELECT to_regclass($1) IS NOT NULL", name).Scan(&exists)
	return exists, err
}

func (s *Store) Close() { s.pool.Close() }

type Run struct {
	Source, Day, Input, Version, ModelHash string
	Policy                                 json.RawMessage
	Rows, Reviews                          int
	PeakBytes                              int64
	Started                                time.Time
}

type SelectedScore struct {
	Row   int64
	Score float64
}

func (s *Store) Find(ctx context.Context, source, day string) (Run, error) {
	run := Run{Source: source, Day: day}
	err := s.pool.QueryRow(ctx, `SELECT input_sha256, model_version, model_sha256, transaction_count,
        review_count, peak_bytes FROM replay_runs WHERE source_sha256=$1 AND day=$2::date`,
		source, day).Scan(&run.Input, &run.Version, &run.ModelHash, &run.Rows, &run.Reviews, &run.PeakBytes)
	if errors.Is(err, pgx.ErrNoRows) {
		return Run{}, ErrNotFound
	}
	return run, err
}

// DayKey identifies one day of one source file.
type DayKey struct{ Source, Day string }

// Completed returns the alert count of every listed day that has been published.
func (s *Store) Completed(ctx context.Context, keys []DayKey) (map[DayKey]int, error) {
	sources, days := make([]string, len(keys)), make([]string, len(keys))
	for i, key := range keys {
		sources[i], days[i] = key.Source, key.Day
	}
	rows, err := s.pool.Query(ctx, `SELECT r.source_sha256, r.day::text, r.review_count FROM replay_runs r
        JOIN unnest($1::text[], $2::text[]) AS wanted(source, day)
          ON r.source_sha256=wanted.source AND r.day=wanted.day::date`, sources, days)
	if err != nil {
		return nil, err
	}
	completed := make(map[DayKey]int)
	var key DayKey
	var alerts int
	_, err = pgx.ForEachRow(rows, []any{&key.Source, &key.Day, &alerts}, func() error {
		completed[key] = alerts
		return nil
	})
	return completed, err
}

// HasRowOverlap performs a read-only check before scoring so cross-day duplicate rows fail fast.
func (s *Store) HasRowOverlap(ctx context.Context, source, input string) error {
	blocks, _, err := scanInputCSV(input, nil)
	if err != nil {
		return err
	}
	_, err = blocks.fetchExistingAndCheck(ctx, s.pool, source)
	return err
}

// Publish commits the run, self-contained selected alerts and processed-row bitmap atomically.
// Unselected transactions and scores are never persisted to PostgreSQL.
func (s *Store) Publish(ctx context.Context, run Run, input, output string, selected []SelectedScore) error {
	if len(selected) != run.Reviews || run.Reviews < 1 || run.Reviews > 100 {
		return errors.New("incorrect selected alert count")
	}
	scoreByRow := make(map[int64]float64, len(selected))
	for _, item := range selected {
		if item.Row < 0 || math.IsNaN(item.Score) || item.Score < 0 || item.Score > 1 {
			return errors.New("invalid selected score")
		}
		if _, dup := scoreByRow[item.Row]; dup {
			return errors.New("duplicate selected row")
		}
		scoreByRow[item.Row] = item.Score
	}
	data, err := os.ReadFile(filepath.Join(output, "alerts.json"))
	if err != nil {
		return err
	}
	var alerts []json.RawMessage
	if err := json.Unmarshal(data, &alerts); err != nil {
		return err
	}
	if len(alerts) != len(selected) {
		return errors.New("incorrect alert count")
	}
	for i, raw := range alerts {
		var item struct {
			Row int64 `json:"row"`
		}
		if err := json.Unmarshal(raw, &item); err != nil || item.Row != selected[i].Row {
			return errors.New("alert order differs from verified selection")
		}
	}
	// Single streaming pass captures both the full-day bitmap and the selected payment details.
	blocks, payments, err := scanInputCSV(input, scoreByRow)
	if err != nil {
		return err
	}
	lockKey, err := sourceLockKey(run.Source)
	if err != nil {
		return err
	}

	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1, $2)", sourceLockClass, lockKey); err != nil {
			return err
		}
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM replay_runs WHERE source_sha256=$1 AND day=$2::date)`,
			run.Source, run.Day).Scan(&exists); err != nil {
			return err
		}
		if exists {
			return ErrConflict
		}
		if err := blocks.mergeAndUpsert(ctx, tx, run.Source); err != nil {
			return err
		}
		var id int64
		err := tx.QueryRow(ctx, `INSERT INTO replay_runs
            (source_sha256,day,input_sha256,model_version,model_sha256,policy,transaction_count,
             review_count,peak_bytes,status,started_at)
            VALUES ($1,$2::date,$3,$4,$5,$6,$7,$8,$9,'completed',$10) RETURNING id`,
			run.Source, run.Day, run.Input, run.Version, run.ModelHash, run.Policy, run.Rows, run.Reviews,
			run.PeakBytes, run.Started).Scan(&id)
		if err != nil {
			return err
		}
		for index, raw := range alerts {
			sel := selected[index]
			pay := payments[sel.Row]
			if _, err := tx.Exec(ctx, `INSERT INTO alerts
                (run_id,source_row,rank,context,score,event_time,sender,recipient,currency,
                 amount,received,receiving_currency,format)
                VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`,
				id, sel.Row, index+1, raw, sel.Score, pay.eventTime, pay.sender, pay.recipient,
				pay.currency, pay.amount, pay.received, pay.receivingCurrency, pay.format); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, "UPDATE replay_runs SET completed_at=clock_timestamp() WHERE id=$1", id)
		return err
	})
	var dbErr *pgconn.PgError
	if errors.As(err, &dbErr) && dbErr.Code == "23505" {
		return ErrConflict
	}
	return err
}

func (s *Store) Queue(ctx context.Context, source, day string) ([]json.RawMessage, error) {
	rows, err := s.pool.Query(ctx, `SELECT a.context FROM alerts a JOIN replay_runs r ON r.id=a.run_id
        WHERE r.source_sha256=$1 AND r.day=$2::date ORDER BY a.rank`, source, day)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []json.RawMessage
	for rows.Next() {
		var item json.RawMessage
		if err := rows.Scan(&item); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, ErrNotFound
	}
	return items, nil
}
