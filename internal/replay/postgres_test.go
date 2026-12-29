package replay

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"financial-crime-risk-analytics/internal/store"
	"github.com/jackc/pgx/v5"
)

// Each test owns a fresh schema. The URL must point at a disposable test database.
func postgresAPI(t *testing.T) (*API, *pgx.Conn, func() *store.Store) {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set TEST_DATABASE_URL for PostgreSQL integration tests")
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	schema := fmt.Sprintf("queue_test_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := admin.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
		admin.Close(ctx)
	})
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	query := u.Query()
	query.Set("search_path", schema)
	u.RawQuery = query.Encode()
	open := func() *store.Store {
		db, err := store.Open(ctx, u.String())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(db.Close)
		return db
	}
	db := open()
	if _, err := admin.Exec(ctx, "SET search_path="+schema); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	manifest := fmt.Sprintf(`{"version":"flow-v1","model_sha256":"%s","policy":{"capacity_per_calendar_day":100}}`, strings.Repeat("a", 64))
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(manifest), 0600); err != nil {
		t.Fatal(err)
	}
	return &API{DB: db, Store: dir, Package: dir, score: scorer(t, scores, alerts)}, admin, open
}

func investigateRequest(t *testing.T, api *API, method, path, body string, code int) []byte {
	t.Helper()
	res := httptest.NewRecorder()
	api.ServeHTTP(res, httptest.NewRequest(method, path, strings.NewReader(body)))
	if res.Code != code {
		t.Fatalf("%s %s: got %d, expected %d: %s", method, path, res.Code, code, res.Body)
	}
	if strings.Contains(res.Body.String(), `"label"`) {
		t.Fatal("simulator label exposed")
	}
	return res.Body.Bytes()
}

func TestPostgresInvestigation(t *testing.T) {
	api, admin, open := postgresAPI(t)
	ctx := context.Background()
	if r := request(t, api, "POST", "/replay", header+first+second+first); r.Code != 200 {
		t.Fatal(r.Body)
	}
	var page store.Page
	body := investigateRequest(t, api, "GET", "/alerts?day="+day+"&status=open&limit=1&offset=1", "", 200)
	if err := json.Unmarshal(body, &page); err != nil || page.Total != 2 || len(page.Items) != 1 || page.Items[0].Rank != 2 {
		t.Fatal(err, string(body))
	}
	id := fmt.Sprintf("/alerts/%d", page.Items[0].ID)
	var detail store.Detail
	body = investigateRequest(t, api, "GET", id, "", 200)
	if err := json.Unmarshal(body, &detail); err != nil || detail.Sender != "1:A" || detail.Received != 300 || len(detail.History) != 0 {
		t.Fatal(err, string(body))
	}
	path := id + "/decisions"
	for _, bad := range []string{`{}`, `{"action":"review","note":"  "}`, `{"action":"delete","note":"x"}`,
		`{"action":"review","note":"a","label":1}`, `{"action":"review","note":"a"} {}`} {
		investigateRequest(t, api, "POST", path, bad, 400)
	}
	for _, bad := range []string{"?limit=0", "?limit=101", "?offset=-1", "?day=2022-02-30", "?status=unknown", "?day=x&day=y"} {
		investigateRequest(t, api, "GET", "/alerts"+bad, "", 400)
	}
	investigateRequest(t, api, "GET", "/alerts/9999", "", 404)
	investigateRequest(t, api, "POST", "/alerts/9999/decisions", `{"action":"dismiss","note":"test"}`, 404)
	investigateRequest(t, api, "POST", path, `{"action":"review","note":"Checked prior activity"}`, 200)
	investigateRequest(t, api, "POST", path, `{"action":"review","note":"Again"}`, 409)
	investigateRequest(t, api, "POST", path, `{"action":"escalate","note":"Needs a second look"}`, 200)
	investigateRequest(t, api, "POST", path, `{"action":"dismiss","note":"Closed"}`, 409)
	before := investigateRequest(t, api, "GET", id, "", 200)
	api.DB.Close()
	restarted := &API{Store: api.Store, Package: api.Package, DB: open(), score: func(context.Context, string, string, string, string) (Summary, error) {
		t.Fatal("replay rescored an existing day")
		return Summary{}, nil
	}}
	if r := request(t, restarted, "POST", "/replay", header+second+first); r.Code != 200 || !strings.Contains(r.Body.String(), `"retry_cached":true`) {
		t.Fatal(r.Body)
	}
	if r := request(t, restarted, "POST", "/replay", header+second); r.Code != 409 {
		t.Fatal(r.Body)
	}
	after := investigateRequest(t, restarted, "GET", id, "", 200)
	if string(before) != string(after) {
		t.Fatal("decision history changed after retry")
	}
	if err := json.Unmarshal(after, &detail); err != nil || detail.Status != "escalated" || len(detail.History) != 2 ||
		detail.History[0].Action != "review" || detail.History[1].Action != "escalate" ||
		detail.History[0].Actor != "local-demo" || detail.History[0].Timestamp.IsZero() ||
		detail.History[1].Timestamp.Before(detail.History[0].Timestamp) {
		t.Fatal(err, string(after))
	}
	body = investigateRequest(t, restarted, "GET", "/alerts?status=open&offset=10", "", 200)
	if err := json.Unmarshal(body, &page); err != nil || page.Total != 1 || len(page.Items) != 0 {
		t.Fatal(err, string(body))
	}
	if r := request(t, restarted, "GET", "/alerts", ""); r.Code != 200 || !strings.HasPrefix(r.Body.String(), "[") {
		t.Fatal(r.Body)
	}
	for table, want := range map[string]int{"replay_runs": 1, "transactions": 2, "scores": 2, "alerts": 2, "decisions": 2} {
		var n int
		if err := admin.QueryRow(ctx, "SELECT count(*) FROM "+table).Scan(&n); err != nil || n != want {
			t.Fatal(table, n, err)
		}
	}
}

func TestPostgresRollbackAndConcurrentDecisions(t *testing.T) {
	api, admin, _ := postgresAPI(t)
	ctx := context.Background()
	exec := func(query string) {
		if _, err := admin.Exec(ctx, query); err != nil {
			t.Fatal(err)
		}
	}
	exec("ALTER TABLE alerts ADD CONSTRAINT force_failure CHECK (rank = 1)")
	if r := request(t, api, "POST", "/replay", header+first+second); r.Code != 500 {
		t.Fatal(r.Body)
	}
	if r := request(t, api, "GET", "/alerts", ""); r.Code != 404 {
		t.Fatal("partially published queue")
	}
	exec("ALTER TABLE alerts DROP CONSTRAINT force_failure")
	if r := request(t, api, "POST", "/replay", header+first+second); r.Code != 200 {
		t.Fatal(r.Body)
	}
	var id int64
	if err := admin.QueryRow(ctx, "SELECT id FROM alerts WHERE rank=1").Scan(&id); err != nil {
		t.Fatal(err)
	}
	path := fmt.Sprintf("/alerts/%d/decisions", id)
	exec("ALTER TABLE alerts ADD CONSTRAINT reject_status CHECK (status='open')")
	investigateRequest(t, api, "POST", path, `{"action":"review","note":"rollback"}`, 500)
	exec("ALTER TABLE alerts DROP CONSTRAINT reject_status")
	responses := make(chan int, 2)
	for _, action := range []string{"dismiss", "escalate"} {
		go func(action string) {
			rec := httptest.NewRecorder()
			body := fmt.Sprintf(`{"action":"%s","note":"Concurrent decision"}`, action)
			api.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, path, strings.NewReader(body)))
			responses <- rec.Code
		}(action)
	}
	a, b := <-responses, <-responses
	if !(a == 200 && b == 409 || b == 200 && a == 409) {
		t.Fatal(a, b)
	}
	detail, err := api.DB.Detail(ctx, id)
	statuses := map[string]string{"dismiss": "dismissed", "escalate": "escalated"}
	if err != nil || len(detail.History) != 1 || detail.Status != statuses[detail.History[0].Action] {
		t.Fatal(err, detail)
	}
}

func TestPostgresNewDayKeepsOpenAlerts(t *testing.T) {
	api, _, _ := postgresAPI(t)
	if r := request(t, api, "POST", "/replay", header+first+second); r.Code != 200 {
		t.Fatal(r.Body)
	}
	next := "2022-09-12"
	change := strings.NewReplacer(day, next, "44,", "45,", "2,"+day, "3,"+next, `"row":44`, `"row":45`, `"row":2`, `"row":3`)
	api.score = scorer(t, change.Replace(scores), change.Replace(alerts))
	post := func(body string) int {
		req := httptest.NewRequest(http.MethodPost, "/replay", strings.NewReader(body))
		req.Header.Set("X-Source-SHA256", strings.Repeat("a", 64))
		req.Header.Set("X-Transaction-Day", next)
		rec := httptest.NewRecorder()
		api.ServeHTTP(rec, req)
		return rec.Code
	}
	if code := post(change.Replace(header + first + second)); code != 200 {
		t.Fatal(code)
	}
	var page store.Page
	data := investigateRequest(t, api, "GET", "/alerts?status=open", "", 200)
	if err := json.Unmarshal(data, &page); err != nil || page.Total != 4 || len(page.Items) != 4 ||
		page.Items[0].Day != next || page.Items[2].Day != day {
		t.Fatal(err, string(data))
	}
}
