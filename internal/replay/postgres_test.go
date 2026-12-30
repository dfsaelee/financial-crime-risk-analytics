package replay

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/bits"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"financial-crime-risk-analytics/internal/store"
	"github.com/jackc/pgx/v5"
)

// Each test owns a fresh schema. The URL must point at a disposable test database.
func postgresEnv(t *testing.T) (dsn string, admin *pgx.Conn, schema string, dir string) {
	t.Helper()
	base := os.Getenv("TEST_DATABASE_URL")
	if base == "" {
		t.Skip("set TEST_DATABASE_URL for PostgreSQL integration tests")
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	schema = fmt.Sprintf("queue_test_%d", time.Now().UnixNano())
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := admin.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Error(err)
		}
		admin.Close(ctx)
	})
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	query := u.Query()
	query.Set("search_path", schema)
	u.RawQuery = query.Encode()
	if _, err := admin.Exec(ctx, "SET search_path="+schema); err != nil {
		t.Fatal(err)
	}
	dir = t.TempDir()
	manifest := fmt.Sprintf(`{"version":"flow-v1","model_sha256":"%s","policy":{"capacity_per_calendar_day":100}}`, strings.Repeat("a", 64))
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(manifest), 0600); err != nil {
		t.Fatal(err)
	}
	return u.String(), admin, schema, dir
}

func postgresAPI(t *testing.T) (*API, *pgx.Conn, func() *store.Store, string) {
	t.Helper()
	dsn, admin, _, dir := postgresEnv(t)
	ctx := context.Background()
	open := func() *store.Store {
		db, err := store.Open(ctx, dsn)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(db.Close)
		return db
	}
	return &API{DB: open(), Store: dir, Package: dir, score: scorer(t, scores, alerts)}, admin, open, dsn
}

func requestWithSource(t *testing.T, api *API, method, path, source, txDay, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("X-Source-SHA256", source)
	req.Header.Set("X-Transaction-Day", txDay)
	response := httptest.NewRecorder()
	api.ServeHTTP(response, req)
	return response
}

func assertNoStagingLeft(t *testing.T, storeDir, source string) {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(storeDir, source))
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".replay-") {
			t.Fatalf("leftover staging directory: %s", entry.Name())
		}
	}
}

func countBitsInDB(t *testing.T, admin *pgx.Conn, source string) int64 {
	t.Helper()
	query := "SELECT bits FROM processed_row_blocks"
	var args []any
	if source != "" {
		query += " WHERE source_sha256=$1"
		args = append(args, source)
	}
	rows, err := admin.Query(context.Background(), query, args...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var total int64
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			t.Fatal(err)
		}
		for _, v := range raw {
			total += int64(bits.OnesCount8(v))
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return total
}

func investigateRequest(t *testing.T, api *API, method, path, body string, code int) []byte {
	t.Helper()
	res := httptest.NewRecorder()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	api.ServeHTTP(res, req)
	if res.Code != code {
		t.Fatalf("%s %s: got %d, expected %d: %s", method, path, res.Code, code, res.Body)
	}
	if strings.Contains(res.Body.String(), `"label"`) {
		t.Fatal("simulator label exposed")
	}
	return res.Body.Bytes()
}

func makeSyntheticDay(txDay string, rowIDs []int64) (csvBody, scoreData, alertData string) {
	var csvB, scoreB strings.Builder
	csvB.WriteString(header)
	scoreB.WriteString("row,time,score,model_version\n")
	type item struct {
		Row     int64             `json:"row"`
		Rank    int               `json:"rank"`
		Score   float64           `json:"score"`
		Version string            `json:"model_version"`
		Drivers []json.RawMessage `json:"drivers"`
	}
	// Give strictly decreasing scores in input order so ranking is unambiguous.
	var items []item
	for i, row := range rowIDs {
		sc := 0.99 - float64(i)*0.001
		fmt.Fprintf(&csvB, "%d,%s 01:01,1:A,2:B,USD,%d,%d,USD,ACH\n", row, txDay, 1000+i, 2000+i)
		fmt.Fprintf(&scoreB, "%d,%s 01:01,%g,flow-v1\n", row, txDay, sc)
		if i < 100 {
			items = append(items, item{Row: row, Rank: i + 1, Score: sc, Version: version, Drivers: []json.RawMessage{}})
		}
	}
	raw, err := json.Marshal(items)
	if err != nil {
		panic(err)
	}
	return csvB.String(), scoreB.String(), string(raw)
}

func stubScorerFor(t *testing.T, rows int, scoreData, alertData string) func(context.Context, string, string, string, string) (Summary, error) {
	t.Helper()
	return func(_ context.Context, _ string, output, _ string, _ string) (Summary, error) {
		if err := os.Mkdir(output, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(output, "scores.csv"), []byte(scoreData), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(output, "alerts.json"), []byte(alertData), 0600); err != nil {
			t.Fatal(err)
		}
		return Summary{Rows: rows, Reviews: min(rows, 100), Version: version, PeakBytes: 42}, nil
	}
}

func TestPostgresInvestigation(t *testing.T) {
	api, admin, open, _ := postgresAPI(t)
	ctx := context.Background()
	src := strings.Repeat("a", 64)
	// Confirm fresh compact setup never creates retired tables.
	for _, retired := range []string{"transactions", "scores"} {
		var exists bool
		if err := admin.QueryRow(ctx, "SELECT to_regclass($1) IS NOT NULL", retired).Scan(&exists); err != nil || exists {
			t.Fatalf("retired table %s should not exist on fresh DB (exists=%v, err=%v)", retired, exists, err)
		}
	}
	if r := request(t, api, "POST", "/replay", header+first+second+first); r.Code != 200 {
		t.Fatal(r.Body)
	}
	assertNoStagingLeft(t, api.Store, src)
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
	// Browsers send these types cross-site without a preflight. The "review" below still succeeds.
	for _, contentType := range []string{"", "text/plain", "application/x-www-form-urlencoded", "multipart/form-data"} {
		req := httptest.NewRequest("POST", path, strings.NewReader(`{"action":"review","note":"cross-site"}`))
		req.Header.Set("Content-Type", contentType)
		res := httptest.NewRecorder()
		api.ServeHTTP(res, req)
		if res.Code != 415 {
			t.Fatal(contentType, res.Code, res.Body)
		}
	}
	for _, bad := range []string{`{}`, `{"action":"review","note":"  "}`, `{"action":"delete","note":"x"}`,
		`{"action":"review","note":"a","label":1}`, `{"action":"review","note":"a"} {}`} {
		investigateRequest(t, api, "POST", path, bad, 400)
	}
	for _, bad := range []string{"?limit=0", "?limit=101", "?offset=-1", "?day=2022-02-30", "?status=unknown", "?day=x&day=y"} {
		investigateRequest(t, api, "GET", "/alerts"+bad, "", 400)
	}
	investigateRequest(t, api, "GET", "/alerts/9999", "", 404)
	investigateRequest(t, api, "POST", "/alerts/9999/decisions", `{"action":"dismiss","note":"test"}`, 404)
	if _, err := api.DB.Decide(ctx, page.Items[0].ID, "delete", "bad"); err == nil {
		t.Fatal("expected Decide to reject invalid action")
	}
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
	assertNoStagingLeft(t, api.Store, src)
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
	for table, want := range map[string]int{"replay_runs": 1, "alerts": 2, "decisions": 2, "processed_row_blocks": 1} {
		var n int
		if err := admin.QueryRow(ctx, "SELECT count(*) FROM "+table).Scan(&n); err != nil || n != want {
			t.Fatal(table, n, err)
		}
	}
	if got := countBitsInDB(t, admin, src); got != 2 {
		t.Fatalf("processed bitmap bits=%d, want 2", got)
	}
}

func TestPostgresRollbackAndConcurrentDecisions(t *testing.T) {
	api, admin, _, _ := postgresAPI(t)
	ctx := context.Background()
	src := strings.Repeat("a", 64)
	exec := func(query string) {
		if _, err := admin.Exec(ctx, query); err != nil {
			t.Fatal(err)
		}
	}
	exec("ALTER TABLE alerts ADD CONSTRAINT force_failure CHECK (rank = 1)")
	if r := request(t, api, "POST", "/replay", header+first+second); r.Code != 500 {
		t.Fatal(r.Body)
	}
	assertNoStagingLeft(t, api.Store, src)
	if r := request(t, api, "GET", "/alerts", ""); r.Code != 404 {
		t.Fatal("partially published queue")
	}
	if got := countBitsInDB(t, admin, src); got != 0 {
		t.Fatalf("bitmap was not rolled back: %d bits remain", got)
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
			req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			api.ServeHTTP(rec, req)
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
	api, _, _, _ := postgresAPI(t)
	if r := request(t, api, "POST", "/replay", header+first+second); r.Code != 200 {
		t.Fatal(r.Body)
	}
	next := "2022-09-12"
	change := strings.NewReplacer(day, next, "44,", "45,", "2,"+day, "3,"+next, `"row":44`, `"row":45`, `"row":2`, `"row":3`)
	api.score = scorer(t, change.Replace(scores), change.Replace(alerts))
	if r := requestWithSource(t, api, http.MethodPost, "/replay", strings.Repeat("a", 64), next, change.Replace(header+first+second)); r.Code != 200 {
		t.Fatal(r.Code, r.Body)
	}
	var page store.Page
	data := investigateRequest(t, api, "GET", "/alerts?status=open", "", 200)
	if err := json.Unmarshal(data, &page); err != nil || page.Total != 4 || len(page.Items) != 4 ||
		page.Items[0].Day != next || page.Items[2].Day != day {
		t.Fatal(err, string(data))
	}
}

func TestPostgresCrossDayAndSparseRowIDs(t *testing.T) {
	api, admin, _, _ := postgresAPI(t)
	srcA := strings.Repeat("a", 64)
	srcB := strings.Repeat("b", 64)

	// 102 rows so two rows (including 1<<40 and 4096) are unselected on day 1.
	rows1 := make([]int64, 102)
	for i := 0; i < 100; i++ {
		rows1[i] = int64(i)
	}
	rows1[100] = 4095
	rows1[101] = 1 << 40 // sparse large 64-bit ID

	csv1, sc1, al1 := makeSyntheticDay("2022-09-11", rows1)
	api.score = stubScorerFor(t, len(rows1), sc1, al1)
	if r := requestWithSource(t, api, "POST", "/replay", srcA, "2022-09-11", csv1); r.Code != 200 {
		t.Fatal(r.Code, r.Body)
	}
	if got := countBitsInDB(t, admin, srcA); got != 102 {
		t.Fatalf("expected 102 bits set, got %d", got)
	}
	var blockCount int
	if err := admin.QueryRow(context.Background(), "SELECT count(*) FROM processed_row_blocks WHERE source_sha256=$1", srcA).Scan(&blockCount); err != nil || blockCount != 2 {
		t.Fatalf("expected 2 sparse blocks (0 and 1<<28), got %d (err=%v)", blockCount, err)
	}

	// Cross-day reuse must fail fast before Python for both selected (row 0) and unselected (row 1<<40) rows.
	api.score = func(context.Context, string, string, string, string) (Summary, error) {
		t.Fatal("scorer should not run when cross-day row overlap is detected")
		return Summary{}, nil
	}
	for _, overlap := range []int64{0, 4095, 1 << 40} {
		csvBad, _, _ := makeSyntheticDay("2022-09-12", []int64{overlap, 5000})
		res := requestWithSource(t, api, "POST", "/replay", srcA, "2022-09-12", csvBad)
		if res.Code != http.StatusConflict || !strings.Contains(res.Body.String(), store.ErrRowConflict.Error()) {
			t.Fatalf("overlap row %d: got %d %q", overlap, res.Code, res.Body.String())
		}
		assertNoStagingLeft(t, api.Store, srcA)
	}

	// Verify transactional recheck inside Publish also returns ErrRowConflict if called directly.
	tmpCSV := filepath.Join(t.TempDir(), "input.csv")
	tmpOut := t.TempDir()
	csvBad, _, alBad := makeSyntheticDay("2022-09-12", []int64{4095})
	if err := os.WriteFile(tmpCSV, []byte(csvBad), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmpOut, "alerts.json"), []byte(alBad), 0600); err != nil {
		t.Fatal(err)
	}
	err := api.DB.Publish(context.Background(), store.Run{
		Source: srcA, Day: "2022-09-12", Input: strings.Repeat("f", 64), Version: version,
		ModelHash: strings.Repeat("a", 64), Policy: json.RawMessage(`{}`),
		Rows: 1, Reviews: 1, PeakBytes: 1, Started: time.Now(),
	}, tmpCSV, tmpOut, []store.SelectedScore{{Row: 4095, Score: 0.99}})
	if !errors.Is(err, store.ErrRowConflict) {
		t.Fatalf("expected ErrRowConflict from Publish, got %v", err)
	}

	// A different source hash may reuse the exact same row IDs.
	csvB, scB, alB := makeSyntheticDay("2022-09-11", []int64{0, 4095, 1 << 40})
	api.score = stubScorerFor(t, 3, scB, alB)
	if r := requestWithSource(t, api, "POST", "/replay", srcB, "2022-09-11", csvB); r.Code != 200 {
		t.Fatalf("different source failed to reuse row IDs: %d %s", r.Code, r.Body.String())
	}
}

func TestPostgresConcurrentReplays(t *testing.T) {
	dsn, admin, _, _ := postgresEnv(t)
	ctx := context.Background()
	open := func() *store.Store {
		db, err := store.Open(ctx, dsn)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(db.Close)
		return db
	}
	src := strings.Repeat("a", 64)
	dir1, dir2 := t.TempDir(), t.TempDir()
	manifest := fmt.Sprintf(`{"version":"flow-v1","model_sha256":"%s","policy":{"capacity_per_calendar_day":100}}`, strings.Repeat("a", 64))
	for _, d := range []string{dir1, dir2} {
		if err := os.WriteFile(filepath.Join(d, "manifest.json"), []byte(manifest), 0600); err != nil {
			t.Fatal(err)
		}
	}

	slowScore := func(scoreData, alertData string, gate chan struct{}) func(context.Context, string, string, string, string) (Summary, error) {
		return func(_ context.Context, _ string, output, _, _ string) (Summary, error) {
			if gate != nil {
				<-gate
			}
			if err := os.Mkdir(output, 0700); err != nil {
				return Summary{}, err
			}
			_ = os.WriteFile(filepath.Join(output, "scores.csv"), []byte(scoreData), 0600)
			_ = os.WriteFile(filepath.Join(output, "alerts.json"), []byte(alertData), 0600)
			return Summary{Rows: 2, Reviews: 2, Version: version, PeakBytes: 10}, nil
		}
	}

	// 1. Two separate API instances racing on the same day with identical content.
	gate := make(chan struct{})
	api1 := &API{DB: open(), Store: dir1, Package: dir1, score: slowScore(scores, alerts, gate)}
	api2 := &API{DB: open(), Store: dir2, Package: dir2, score: slowScore(scores, alerts, gate)}
	type result struct {
		code int
		body string
	}
	resCh := make(chan result, 2)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		r := requestWithSource(t, api1, "POST", "/replay", src, day, header+first+second)
		resCh <- result{r.Code, r.Body.String()}
	}()
	go func() {
		defer wg.Done()
		r := requestWithSource(t, api2, "POST", "/replay", src, day, header+second+first)
		resCh <- result{r.Code, r.Body.String()}
	}()
	time.Sleep(150 * time.Millisecond)
	close(gate)
	wg.Wait()
	r1, r2 := <-resCh, <-resCh
	if r1.code != 200 || r2.code != 200 {
		t.Fatalf("expected both identical concurrent replays to return 200, got %+v %+v", r1, r2)
	}
	if strings.Contains(r1.body, `"retry_cached":true`) == strings.Contains(r2.body, `"retry_cached":true`) {
		t.Fatalf("expected exactly one cached retry, got %s and %s", r1.body, r2.body)
	}
	var runs int
	if err := admin.QueryRow(ctx, "SELECT count(*) FROM replay_runs").Scan(&runs); err != nil || runs != 1 {
		t.Fatalf("expected 1 run, got %d (err=%v)", runs, err)
	}

	// 2. Two separate API instances racing on two different new days with an overlapping row ID (row 900).
	nextA, nextB := "2022-09-12", "2022-09-13"
	csvA, scA, alA := makeSyntheticDay(nextA, []int64{900, 901})
	csvB, scB, alB := makeSyntheticDay(nextB, []int64{900, 902})
	gate2 := make(chan struct{})
	api1.score = slowScore(scA, alA, gate2)
	api2.score = slowScore(scB, alB, gate2)
	resCh2 := make(chan result, 2)
	wg.Add(2)
	go func() {
		defer wg.Done()
		r := requestWithSource(t, api1, "POST", "/replay", src, nextA, csvA)
		resCh2 <- result{r.Code, r.Body.String()}
	}()
	go func() {
		defer wg.Done()
		r := requestWithSource(t, api2, "POST", "/replay", src, nextB, csvB)
		resCh2 <- result{r.Code, r.Body.String()}
	}()
	time.Sleep(150 * time.Millisecond)
	close(gate2)
	wg.Wait()
	c1, c2 := <-resCh2, <-resCh2
	okAndConflict := (c1.code == 200 && c2.code == 409 && strings.Contains(c2.body, store.ErrRowConflict.Error())) ||
		(c2.code == 200 && c1.code == 409 && strings.Contains(c1.body, store.ErrRowConflict.Error()))
	if !okAndConflict {
		t.Fatalf("expected 200 + 409 row conflict, got %+v and %+v", c1, c2)
	}
}

func TestPostgresBadManifestFailsBeforeScoring(t *testing.T) {
	api, _, _, _ := postgresAPI(t)
	api.Package = t.TempDir() // no manifest.json
	api.score = func(context.Context, string, string, string, string) (Summary, error) {
		t.Fatal("scorer should not run when manifest is missing")
		return Summary{}, nil
	}
	res := request(t, api, "POST", "/replay", header+first+second)
	if res.Code != http.StatusInternalServerError || !strings.Contains(res.Body.String(), "invalid model manifest") {
		t.Fatalf("got %d %q", res.Code, res.Body.String())
	}
	assertNoStagingLeft(t, api.Store, strings.Repeat("a", 64))
}

func TestPostgresRefusesOldSchema(t *testing.T) {
	cases := []struct {
		name      string
		ddl       string
		wantAlert bool
	}{
		{"transactions table", "CREATE TABLE transactions (id int)", false},
		{"scores table", "CREATE TABLE scores (id int)", false},
		{"old alerts table", "CREATE TABLE alerts (id bigint PRIMARY KEY, run_id bigint, source_row bigint, rank int, context jsonb)", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dsn, admin, _, _ := postgresEnv(t)
			ctx := context.Background()
			if _, err := admin.Exec(ctx, tc.ddl); err != nil {
				t.Fatal(err)
			}
			if _, err := store.Open(ctx, dsn); !errors.Is(err, store.ErrOldSchema) {
				t.Fatalf("expected ErrOldSchema, got %v", err)
			}
			var hasAlerts bool
			if err := admin.QueryRow(ctx, "SELECT to_regclass('alerts') IS NOT NULL").Scan(&hasAlerts); err != nil {
				t.Fatal(err)
			}
			if hasAlerts != tc.wantAlert {
				t.Fatalf("hasAlerts=%v, want %v", hasAlerts, tc.wantAlert)
			}
		})
	}
}

func TestPostgresFullFixtureParity(t *testing.T) {
	if os.Getenv("FULL_FIXTURE") != "1" {
		t.Skip("set FULL_FIXTURE=1 with TEST_DATABASE_URL and REPLAY_PACKAGE to run the 830,143-row parity check")
	}
	pkg := os.Getenv("REPLAY_PACKAGE")
	if pkg == "" {
		t.Skip("set REPLAY_PACKAGE to a trusted flow-v1 package")
	}
	root := filepath.Join("..", "..")
	fixtureDir := filepath.Join(root, "docs", "replay-fixture")
	rawFixture, err := os.ReadFile(filepath.Join(fixtureDir, "fixture.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Date         string            `json:"date"`
		Rows         int               `json:"rows"`
		SourceSHA256 string            `json:"source_sha256"`
		ReviewCount  int               `json:"review_count"`
		SHA256       map[string]string `json:"sha256"`
	}
	if err := json.Unmarshal(rawFixture, &fixture); err != nil {
		t.Fatal(err)
	}
	for name, expected := range fixture.SHA256 {
		data, err := os.ReadFile(filepath.Join(fixtureDir, name))
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(data)
		if hex.EncodeToString(sum[:]) != expected {
			t.Fatalf("fixture checksum mismatch for %s", name)
		}
	}

	dsn, admin, _, _ := postgresEnv(t)
	ctx := context.Background()
	db, err := store.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	stageRoot := t.TempDir()
	verifyStore := t.TempDir()
	var capturedSummary Summary
	api := &API{
		DB:      db,
		Store:   stageRoot,
		Python:  "python",
		Package: pkg,
		onValidated: func(_ string, output string, summary Summary) error {
			capturedSummary = summary
			dest := filepath.Join(verifyStore, fixture.SourceSHA256, fixture.Date)
			if err := os.MkdirAll(dest, 0700); err != nil {
				return err
			}
			for _, name := range []string{"scores.csv", "alerts.json"} {
				data, err := os.ReadFile(filepath.Join(output, name))
				if err != nil {
					return err
				}
				if err := os.WriteFile(filepath.Join(dest, name), data, 0600); err != nil {
					return err
				}
			}
			sumBytes, err := json.Marshal(summary)
			if err != nil {
				return err
			}
			return os.WriteFile(filepath.Join(dest, "summary.json"), sumBytes, 0600)
		},
	}

	start := time.Now()
	csvFile, err := os.Open(filepath.Join(fixtureDir, "transactions.csv"))
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/replay", csvFile)
	req.Header.Set("X-Source-SHA256", fixture.SourceSHA256)
	req.Header.Set("X-Transaction-Day", fixture.Date)
	rec := httptest.NewRecorder()
	api.ServeHTTP(rec, req)
	csvFile.Close()
	if rec.Code != 200 {
		t.Fatalf("full replay failed: %d %s", rec.Code, rec.Body.String())
	}
	assertNoStagingLeft(t, stageRoot, fixture.SourceSHA256)

	// Retrieve DB-backed header queue and run scorer/verify_replay.py against temp copy.
	qRec := requestWithSource(t, api, http.MethodGet, "/alerts", fixture.SourceSHA256, fixture.Date, "")
	if qRec.Code != 200 {
		t.Fatalf("GET /alerts failed: %d %s", qRec.Code, qRec.Body.String())
	}
	respPath := filepath.Join(t.TempDir(), "response.json")
	if err := os.WriteFile(respPath, qRec.Body.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	elapsed := time.Since(start).Seconds()
	cmd := exec.Command("python", filepath.Join(root, "scorer", "verify_replay.py"),
		"--store", verifyStore, "--response", respPath, "--elapsed", fmt.Sprintf("%.4f", elapsed))
	verifyOut, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("verify_replay.py failed: %v\n%s", err, verifyOut)
	}
	t.Logf("verify_replay.py output:\n%s", verifyOut)

	// Record one escalation, restart store.Open, replay and confirm cached retry + preserved decision.
	page, err := db.List(ctx, fixture.Date, "open", 1, 0)
	if err != nil || page.Total != fixture.ReviewCount {
		t.Fatalf("list failed: %+v err=%v", page, err)
	}
	alertID := page.Items[0].ID
	if _, err := db.Decide(ctx, alertID, "escalate", "Check payment against earlier account activity."); err != nil {
		t.Fatal(err)
	}
	before, err := db.Detail(ctx, alertID)
	if err != nil {
		t.Fatal(err)
	}
	db.Close()

	db2, err := store.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db2.Close()
	restarted := &API{DB: db2, Store: stageRoot, Python: "python", Package: pkg, score: func(context.Context, string, string, string, string) (Summary, error) {
		t.Fatal("retry rescored completed day")
		return Summary{}, nil
	}}
	csvFile2, err := os.Open(filepath.Join(fixtureDir, "transactions.csv"))
	if err != nil {
		t.Fatal(err)
	}
	req2 := httptest.NewRequest(http.MethodPost, "/replay", csvFile2)
	req2.Header.Set("X-Source-SHA256", fixture.SourceSHA256)
	req2.Header.Set("X-Transaction-Day", fixture.Date)
	rec2 := httptest.NewRecorder()
	restarted.ServeHTTP(rec2, req2)
	csvFile2.Close()
	if rec2.Code != 200 || !strings.Contains(rec2.Body.String(), `"retry_cached":true`) {
		t.Fatalf("expected cached retry, got %d %s", rec2.Code, rec2.Body.String())
	}
	assertNoStagingLeft(t, stageRoot, fixture.SourceSHA256)

	after, err := db2.Detail(ctx, alertID)
	if err != nil || after.ID != before.ID || after.Status != "escalated" || len(after.History) != 1 ||
		after.History[0] != before.History[0] {
		t.Fatalf("decision mismatch after restart: before=%+v after=%+v err=%v", before, after, err)
	}

	// Verify exact row counts and bitmap bit count.
	for table, want := range map[string]int{"replay_runs": 1, "alerts": fixture.ReviewCount, "decisions": 1} {
		var n int
		if err := admin.QueryRow(ctx, "SELECT count(*) FROM "+table).Scan(&n); err != nil || n != want {
			t.Fatalf("%s count=%d want=%d err=%v", table, n, want, err)
		}
	}
	if bitsCount := countBitsInDB(t, admin, fixture.SourceSHA256); bitsCount != int64(fixture.Rows) {
		t.Fatalf("bitmap bits=%d want=%d", bitsCount, fixture.Rows)
	}
	for _, retired := range []string{"transactions", "scores"} {
		var exists bool
		if err := admin.QueryRow(ctx, "SELECT to_regclass($1) IS NOT NULL", retired).Scan(&exists); err != nil || exists {
			t.Fatalf("table %s should not exist in compact DB", retired)
		}
	}

	t.Logf("full fixture summary: rows=%d reviews=%d peak_bytes=%d elapsed=%.2fs",
		capturedSummary.Rows, capturedSummary.Reviews, capturedSummary.PeakBytes, elapsed)

	// Measure relation sizes for compact schema.
	rows, err := admin.Query(ctx, `
		SELECT c.relname,
		       pg_table_size(c.oid),
		       pg_indexes_size(c.oid),
		       pg_total_relation_size(c.oid)
		FROM pg_class c
		JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = current_schema() AND c.relkind = 'r'
		ORDER BY c.relname`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		var tableSz, idxSz, totalSz int64
		if err := rows.Scan(&name, &tableSz, &idxSz, &totalSz); err != nil {
			t.Fatal(err)
		}
		t.Logf("size %s: table=%d indexes=%d total=%d", name, tableSz, idxSz, totalSz)
	}
}
