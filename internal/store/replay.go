// Package store publishes complete days and records investigator decisions in PostgreSQL.
package store

import (
	"context"
	_ "embed"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed migrations/001_queue.sql
var schema string

var (
	ErrConflict = errors.New("conflicting replay or decision")
	ErrNotFound = errors.New("alert or replay not found")
)

type Store struct {
	pool *pgxpool.Pool
}

func Open(ctx context.Context, url string) (*Store, error) {
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, err
	}
	// Serialize schema creation if two local servers start at once.
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(720013)"); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, schema)
		return err
	})
	if err != nil {
		pool.Close()
		return nil, fmt.Errorf("initialize review schema: %w", err)
	}
	return &Store{pool: pool}, nil
}

func (s *Store) Close() { s.pool.Close() }

type Run struct {
	Source, Day, Input, Version, ModelHash string
	Policy                                 json.RawMessage
	Rows, Reviews                          int
	PeakBytes                              int64
	Started                                time.Time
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

// Publish uses the validated files as streaming COPY inputs. The run is visible only
// after every payment, score and ranked alert has been committed.
func (s *Store) Publish(ctx context.Context, run Run, input, output string) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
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
		err = copyCSV(ctx, tx, input, "transactions",
			[]string{"run_id", "source_sha256", "source_row", "event_time", "sender", "recipient", "currency",
				"amount", "received", "receiving_currency", "format"}, run.Rows,
			func(fields []string) ([]any, error) {
				if len(fields) != 9 {
					return nil, errors.New("invalid transaction")
				}
				row, err := strconv.ParseInt(fields[0], 10, 64)
				if err != nil {
					return nil, err
				}
				at, err := time.Parse("2006-01-02 15:04", fields[1])
				if err != nil {
					return nil, err
				}
				amount, err := strconv.ParseInt(fields[5], 10, 64)
				if err != nil {
					return nil, err
				}
				received, err := strconv.ParseInt(fields[6], 10, 64)
				if err != nil {
					return nil, err
				}
				return []any{id, run.Source, row, at, fields[2], fields[3], fields[4], amount, received, fields[7], fields[8]}, nil
			})
		if err != nil {
			return err
		}
		err = copyCSV(ctx, tx, filepath.Join(output, "scores.csv"), "scores",
			[]string{"run_id", "source_row", "score"}, run.Rows,
			func(fields []string) ([]any, error) {
				if len(fields) != 4 {
					return nil, errors.New("invalid score")
				}
				row, err := strconv.ParseInt(fields[0], 10, 64)
				if err != nil {
					return nil, err
				}
				value, err := strconv.ParseFloat(fields[2], 64)
				return []any{id, row, value}, err
			})
		if err != nil {
			return err
		}
		data, err := os.ReadFile(filepath.Join(output, "alerts.json"))
		if err != nil {
			return err
		}
		var alerts []json.RawMessage
		if err := json.Unmarshal(data, &alerts); err != nil {
			return err
		}
		if len(alerts) != run.Reviews {
			return errors.New("incorrect alert count")
		}
		for index, raw := range alerts {
			var item struct {
				Row int64 `json:"row"`
			}
			if err := json.Unmarshal(raw, &item); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO alerts(run_id,source_row,rank,context)
                VALUES($1,$2,$3,$4)`, id, item.Row, index+1, raw); err != nil {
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

func copyCSV(ctx context.Context, tx pgx.Tx, path, table string, columns []string, expected int,
	decode func([]string) ([]any, error)) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	reader := csv.NewReader(file)
	reader.ReuseRecord = true
	if _, err := reader.Read(); err != nil {
		return err
	}
	rows := pgx.CopyFromFunc(func() ([]any, error) {
		fields, err := reader.Read()
		if err == io.EOF {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		return decode(fields)
	})
	n, err := tx.CopyFrom(ctx, pgx.Identifier{table}, columns, rows)
	if err != nil {
		return fmt.Errorf("copy %s: %w", table, err)
	}
	if n != int64(expected) {
		return fmt.Errorf("incomplete %s", table)
	}
	return nil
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
