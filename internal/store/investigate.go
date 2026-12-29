package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

type Alert struct {
	ID        int64   `json:"id"`
	Day       string  `json:"day"`
	Source    string  `json:"source_sha256"`
	Row       int64   `json:"row"`
	Rank      int     `json:"rank"`
	Status    string  `json:"status"`
	Score     float64 `json:"score"`
	Model     string  `json:"model_version"`
	Timestamp string  `json:"timestamp"`
	Amount    int64   `json:"amount_millionths"`
	Currency  string  `json:"currency"`
	Format    string  `json:"format"`
}

type Page struct {
	Items []Alert `json:"items"`
	Total int     `json:"total"`
}

type Decision struct {
	Action    string    `json:"action"`
	Note      string    `json:"note"`
	Actor     string    `json:"actor"`
	Timestamp time.Time `json:"timestamp"`
}

type Detail struct {
	Alert
	Sender            string          `json:"sender"`
	Recipient         string          `json:"recipient"`
	Received          int64           `json:"received_millionths"`
	ReceivingCurrency string          `json:"receiving_currency"`
	Earlier           json.RawMessage `json:"earlier_same_day"`
	SentLastHour      int             `json:"sender_sent_last_hour"`
	ReceivedLastHour  int             `json:"sender_received_last_hour"`
	Drivers           json.RawMessage `json:"drivers"`
	History           []Decision      `json:"history"`
}

const fields = `a.id, r.day::text, r.source_sha256, a.source_row, a.rank, a.status, s.score,
    r.model_version, t.event_time::text, t.amount, t.currency, t.format`
const joins = ` FROM alerts a JOIN replay_runs r ON r.id=a.run_id
    JOIN transactions t ON (t.run_id,t.source_row)=(a.run_id,a.source_row)
    JOIN scores s ON (s.run_id,s.source_row)=(a.run_id,a.source_row)`

func (a *Alert) destinations() []any {
	return []any{&a.ID, &a.Day, &a.Source, &a.Row, &a.Rank, &a.Status, &a.Score, &a.Model,
		&a.Timestamp, &a.Amount, &a.Currency, &a.Format}
}

func (s *Store) List(ctx context.Context, day, status string, limit, offset int) (Page, error) {
	page := Page{Items: []Alert{}}
	filter := ` WHERE (nullif($1,'')::date IS NULL OR r.day=nullif($1,'')::date)
         AND ($2='' OR a.status=$2)`
	// A concurrent decision must not change the total between the two queries.
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly},
		func(tx pgx.Tx) error {
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM alerts a JOIN replay_runs r ON r.id=a.run_id`+
				filter, day, status).Scan(&page.Total); err != nil {
				return err
			}
			rows, err := tx.Query(ctx, "SELECT "+fields+joins+filter+
				" ORDER BY r.day DESC,a.rank,a.id LIMIT $3 OFFSET $4", day, status, limit, offset)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var alert Alert
				if err := rows.Scan(alert.destinations()...); err != nil {
					return err
				}
				page.Items = append(page.Items, alert)
			}
			return rows.Err()
		})
	return page, err
}

func (s *Store) Detail(ctx context.Context, id int64) (Detail, error) {
	var result Detail
	// Fetch the status and decision history in a single snapshot.
	query := "SELECT " + fields + `, t.sender, t.recipient, t.received, t.receiving_currency,
        a.context->'earlier_same_day', coalesce((a.context->>'sender_sent_last_hour')::int,0),
        coalesce((a.context->>'sender_received_last_hour')::int,0), a.context->'drivers',
        coalesce((SELECT jsonb_agg(jsonb_build_object('action', action, 'note', note, 'actor', actor,
            'timestamp', decided_at) ORDER BY id) FROM decisions WHERE alert_id=a.id),'[]'::jsonb)` +
		joins + " WHERE a.id=$1"
	dest := append(result.destinations(), &result.Sender, &result.Recipient, &result.Received, &result.ReceivingCurrency,
		&result.Earlier, &result.SentLastHour, &result.ReceivedLastHour, &result.Drivers, &result.History)
	err := s.pool.QueryRow(ctx, query, id).Scan(dest...)
	if errors.Is(err, pgx.ErrNoRows) {
		return Detail{}, ErrNotFound
	}
	for i := range result.History {
		result.History[i].Timestamp = result.History[i].Timestamp.UTC()
	}
	return result, err
}

type Outcome struct {
	Status   string   `json:"status"`
	Decision Decision `json:"decision"`
}

func (s *Store) Decide(ctx context.Context, id int64, action, note string) (Outcome, error) {
	next := map[string]string{"review": "reviewed", "dismiss": "dismissed", "escalate": "escalated"}[action]
	outcome := Outcome{Status: next, Decision: Decision{Action: action, Note: note, Actor: "local-demo"}}
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var current string
		err := tx.QueryRow(ctx, "SELECT status FROM alerts WHERE id=$1 FOR UPDATE", id).Scan(&current)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if current != "open" && !(current == "reviewed" && action != "review") {
			return ErrConflict
		}
		err = tx.QueryRow(ctx, `INSERT INTO decisions(alert_id, action, note, actor) VALUES ($1,$2,$3,$4)
           RETURNING decided_at`, id, action, note, outcome.Decision.Actor).Scan(&outcome.Decision.Timestamp)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, "UPDATE alerts SET status=$2 WHERE id=$1", id, next)
		return err
	})
	outcome.Decision.Timestamp = outcome.Decision.Timestamp.UTC()
	return outcome, err
}
