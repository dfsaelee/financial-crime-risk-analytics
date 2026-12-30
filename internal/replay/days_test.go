package replay

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"financial-crime-risk-analytics/internal/store"
)

type scoreFunc = func(context.Context, string, string, string, string) (Summary, error)

var sourceA, sourceB = strings.Repeat("a", 64), strings.Repeat("b", 64)

const dayContent = header + first + second

func catalogItem(source, file string) catalogDay {
	return catalogDay{Dataset: "HI-Small", Day: day, Source: source, File: file, Rows: 2}
}

func writeCatalog(t *testing.T, dir string, value any) {
	t.Helper()
	data, ok := value.(string)
	if !ok {
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		data = string(raw)
	}
	if err := os.WriteFile(filepath.Join(dir, "days.json"), []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestLoadDaysRejectsBadCatalogs(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.csv"), []byte(dayContent), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "folder.csv"), 0700); err != nil {
		t.Fatal(err)
	}
	api := &API{}
	if err := api.LoadDays(dir); err == nil {
		t.Fatal("expected a missing catalog to fail")
	}
	good := catalogItem(sourceA, "a.csv")
	change := func(edit func(*catalogDay)) []catalogDay {
		item := good
		edit(&item)
		return []catalogDay{item}
	}
	valid, err := json.Marshal([]catalogDay{good})
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]struct {
		catalog any
		message string
	}{
		"not JSON":      {"nope", "invalid JSON"},
		"null":          {"null", "invalid JSON"},
		"object":        {"{}", "invalid JSON"},
		"trailing data": {string(valid) + "[]", "invalid JSON"},
		"unknown field": {strings.Replace(string(valid), `"rows"`, `"label":1,"rows"`, 1), "unknown field"},
		"no dataset":    {change(func(d *catalogDay) { d.Dataset = "" }), "missing dataset"},
		"bad day":       {change(func(d *catalogDay) { d.Day = "2022-02-30" }), "expected day"},
		"short hash":    {change(func(d *catalogDay) { d.Source = "abc" }), "SHA-256"},
		"upper hash":    {change(func(d *catalogDay) { d.Source = strings.Repeat("A", 64) }), "SHA-256"},
		"zero rows":     {change(func(d *catalogDay) { d.Rows = 0 }), "rows must be"},
		"duplicate":     {[]catalogDay{good, good}, "duplicate"},
		"parent path":   {change(func(d *catalogDay) { d.File = "../a.csv" }), "plain file name"},
		"backslash":     {change(func(d *catalogDay) { d.File = `..\a.csv` }), "plain file name"},
		"drive":         {change(func(d *catalogDay) { d.File = "C:a.csv" }), "plain file name"},
		"dot dot":       {change(func(d *catalogDay) { d.File = ".." }), "plain file name"},
		"empty file":    {change(func(d *catalogDay) { d.File = "" }), "plain file name"},
		"missing file":  {change(func(d *catalogDay) { d.File = "b.csv" }), "missing file"},
		"directory":     {change(func(d *catalogDay) { d.File = "folder.csv" }), "missing file"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			writeCatalog(t, dir, tc.catalog)
			if err := api.LoadDays(dir); err == nil || !strings.Contains(err.Error(), tc.message) {
				t.Fatalf("got %v, expected %q", err, tc.message)
			}
		})
	}
	writeCatalog(t, dir, []catalogDay{good, catalogItem(sourceB, "a.csv")})
	if err := api.LoadDays(dir); err != nil {
		t.Fatal(err)
	}
	api.Close()
	api.Close()
}

// daysAPI serves a catalog holding the same two payments under two sources.
func daysAPI(t *testing.T) (*API, string) {
	t.Helper()
	api, _, _, _ := postgresAPI(t)
	dir := t.TempDir()
	for _, name := range []string{"a.csv", "b.csv"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(dayContent), 0600); err != nil {
			t.Fatal(err)
		}
	}
	writeCatalog(t, dir, []catalogDay{catalogItem(sourceA, "a.csv"), catalogItem(sourceB, "b.csv")})
	if err := api.LoadDays(dir); err != nil {
		t.Fatal(err)
	}
	// Runs before the database and temporary folders are cleaned up.
	t.Cleanup(api.Close)
	return api, dir
}

// gated blocks scoring until release is closed or the job is cancelled.
func gated(next scoreFunc) (score scoreFunc, started, release chan struct{}) {
	started, release = make(chan struct{}, 1), make(chan struct{})
	return func(ctx context.Context, input, output, day, source string) (Summary, error) {
		started <- struct{}{}
		select {
		case <-release:
			return next(ctx, input, output, day, source)
		case <-ctx.Done():
			return Summary{}, ctx.Err()
		}
	}, started, release
}

func await(t *testing.T, signal <-chan struct{}) {
	t.Helper()
	select {
	case <-signal:
	case <-time.After(10 * time.Second):
		t.Fatal("timed out")
	}
}

func postDay(api *API, ctx context.Context, contentType, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/days/replay", strings.NewReader(body)).WithContext(ctx)
	req.Header.Set("Content-Type", contentType)
	response := httptest.NewRecorder()
	api.ServeHTTP(response, req)
	return response
}

func dayBody(source string) string {
	return fmt.Sprintf(`{"day":"%s","source_sha256":"%s"}`, day, source)
}

func startDay(t *testing.T, api *API, source string, code int) string {
	t.Helper()
	response := postDay(api, context.Background(), "application/json", dayBody(source))
	if response.Code != code {
		t.Fatalf("got %d, expected %d: %s", response.Code, code, response.Body)
	}
	return response.Body.String()
}

func listDays(t *testing.T, api *API) []dayEntry {
	t.Helper()
	var entries []dayEntry
	if err := json.Unmarshal(investigateRequest(t, api, "GET", "/days", "", 200), &entries); err != nil {
		t.Fatal(err)
	}
	return entries
}

// finished waits for the background job and returns the first day.
func finished(t *testing.T, api *API) dayEntry {
	t.Helper()
	api.days.running.Wait()
	return listDays(t, api)[0]
}

func TestDaysWithoutCatalogOrDatabase(t *testing.T) {
	fileMode := &API{Store: t.TempDir()}
	for _, path := range []string{"/days", "/days/replay"} {
		response := httptest.NewRecorder()
		fileMode.ServeHTTP(response, httptest.NewRequest("GET", path, nil))
		if response.Code != 400 {
			t.Fatal(path, response.Code, response.Body)
		}
	}
	api, _, _, _ := postgresAPI(t)
	if got := string(investigateRequest(t, api, "GET", "/days", "", 200)); got != "[]\n" {
		t.Fatal(got)
	}
	startDay(t, api, sourceA, 404)
	api.Close()
}

func TestPostgresDayReplay(t *testing.T) {
	api, _ := daysAPI(t)
	score, started, release := gated(scorer(t, scores, alerts))
	api.score = score

	want := catalogItem(sourceA, "").entry("ready")
	if entries := listDays(t, api); len(entries) != 2 || entries[0] != want {
		t.Fatal(entries)
	}
	response := postDay(api, context.Background(), "application/json; charset=utf-8", dayBody(sourceA))
	var accepted dayEntry
	want.Status = "scoring"
	if response.Code != 202 || response.Header().Get("Content-Type") != "application/json" ||
		json.Unmarshal(response.Body.Bytes(), &accepted) != nil || accepted != want {
		t.Fatal(response.Code, response.Header(), response.Body)
	}
	await(t, started)
	// Listing answers while the job holds the replay slot.
	if entries := listDays(t, api); entries[0] != want || entries[1].Status != "ready" {
		t.Fatal(entries)
	}
	for _, source := range []string{sourceA, sourceB} {
		if body := startDay(t, api, source, 409); !strings.Contains(body, "another day is scoring") {
			t.Fatal(body)
		}
	}
	close(release)
	want.Status, want.Alerts = "completed", 2
	if got := finished(t, api); got != want {
		t.Fatal(got)
	}
	if body := startDay(t, api, sourceA, 409); !strings.Contains(body, "this day is completed") {
		t.Fatal(body)
	}
	assertNoStagingLeft(t, api.Store, sourceA)
}

func TestPostgresDayRequestChecks(t *testing.T) {
	api, _ := daysAPI(t)
	api.score = func(context.Context, string, string, string, string) (Summary, error) {
		t.Error("a refused request started scoring")
		return Summary{}, errors.New("unexpected")
	}
	for _, contentType := range []string{"", "text/plain", "application/x-www-form-urlencoded", "multipart/form-data"} {
		if r := postDay(api, context.Background(), contentType, dayBody(sourceA)); r.Code != 415 {
			t.Fatal(contentType, r.Code, r.Body)
		}
	}
	for _, body := range []string{"", "[]", "{}", dayBody("abc"), dayBody(sourceA) + "{}",
		strings.Replace(dayBody(sourceA), day, "11-09-2022", 1),
		strings.Replace(dayBody(sourceA), "}", `,"file":"a.csv"}`, 1),
		dayBody(sourceA) + strings.Repeat(" ", 2<<10)} {
		if r := postDay(api, context.Background(), "application/json", body); r.Code != 400 {
			t.Fatal(body, r.Code, r.Body)
		}
	}
	startDay(t, api, strings.Repeat("c", 64), 404)
	investigateRequest(t, api, "POST", "/days", "", 405)
	investigateRequest(t, api, "GET", "/days/replay", "", 405)
	api.days.running.Wait()
}

func TestPostgresDaySimultaneousStarts(t *testing.T) {
	api, _ := daysAPI(t)
	score, _, release := gated(scorer(t, scores, alerts))
	api.score = score
	codes := make(chan int, 8)
	begin := make(chan struct{})
	for i := range cap(codes) {
		go func() {
			<-begin
			source := []string{sourceA, sourceB}[i%2]
			codes <- postDay(api, context.Background(), "application/json", dayBody(source)).Code
		}()
	}
	close(begin)
	counts := map[int]int{}
	for range cap(codes) {
		counts[<-codes]++
	}
	close(release)
	if counts[202] != 1 || counts[409] != cap(codes)-1 {
		t.Fatal(counts)
	}
}

func TestPostgresDayFailures(t *testing.T) {
	api, dir := daysAPI(t)
	good := scorer(t, scores, alerts)
	traceback := `Traceback (most recent call last): File "C:\secret\score_day.py"`
	cases := []struct {
		name    string
		score   scoreFunc
		prepare func()
		message string
	}{
		{"scorer", func(context.Context, string, string, string, string) (Summary, error) {
			return Summary{}, errors.New(traceback)
		}, nil, "Scoring failed. See the server log."},
		{"panic", func(context.Context, string, string, string, string) (Summary, error) {
			panic(traceback)
		}, nil, "Replay failed. See the server log."},
		{"bad file", good, func() {
			os.WriteFile(filepath.Join(dir, "a.csv"), []byte("label\n"), 0600)
		}, "The prepared day file is not valid. See the server log."},
		{"deleted file", good, func() {
			os.Remove(filepath.Join(dir, "a.csv"))
		}, "The prepared day file could not be opened."},
	}
	for _, tc := range cases {
		api.score = tc.score
		if tc.prepare != nil {
			tc.prepare()
		}
		startDay(t, api, sourceA, 202)
		if got := finished(t, api); got.Status != "failed" || got.Error != tc.message || got.Alerts != 0 {
			t.Fatal(tc.name, got)
		}
		assertNoStagingLeft(t, api.Store, sourceA)
	}
	// Both the state and the replay slot are free again, so a retry works.
	if err := os.WriteFile(filepath.Join(dir, "a.csv"), []byte(dayContent), 0600); err != nil {
		t.Fatal(err)
	}
	api.score = good
	startDay(t, api, sourceA, 202)
	if got := finished(t, api); got.Status != "completed" || got.Error != "" || got.Alerts != 2 {
		t.Fatal(got)
	}
}

func TestPostgresDayOutlivesItsRequest(t *testing.T) {
	api, _ := daysAPI(t)
	score, started, release := gated(scorer(t, scores, alerts))
	api.score = score
	ctx, disconnect := context.WithCancel(context.Background())
	if r := postDay(api, ctx, "application/json", dayBody(sourceA)); r.Code != 202 {
		t.Fatal(r.Code, r.Body)
	}
	disconnect()
	await(t, started)
	close(release)
	if got := finished(t, api); got.Status != "completed" {
		t.Fatal(got)
	}
}

func TestPostgresReplayStopsWhenItsClientLeaves(t *testing.T) {
	api, _, _, _ := postgresAPI(t)
	score, started, _ := gated(scorer(t, scores, alerts))
	api.score = score
	ctx, disconnect := context.WithCancel(context.Background())
	req := httptest.NewRequest("POST", "/replay", strings.NewReader(dayContent)).WithContext(ctx)
	req.Header.Set("X-Source-SHA256", sourceA)
	req.Header.Set("X-Transaction-Day", day)
	response := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		api.ServeHTTP(response, req)
		close(done)
	}()
	await(t, started)
	disconnect()
	await(t, done)
	if response.Code != 502 || response.Body.String() != "scorer failed: context canceled\n" {
		t.Fatal(response.Code, response.Body)
	}
}

func TestPostgresCloseCancelsScoring(t *testing.T) {
	api, _ := daysAPI(t)
	score, started, _ := gated(scorer(t, scores, alerts))
	api.score = score
	startDay(t, api, sourceA, 202)
	await(t, started)
	done := make(chan struct{})
	go func() {
		api.Close()
		api.Close()
		close(done)
	}()
	await(t, done)
	// No waiting here: Close must return only after the job has cleaned up.
	assertNoStagingLeft(t, api.Store, sourceA)
	if got := listDays(t, api)[0]; got.Status != "failed" {
		t.Fatal(got)
	}
	startDay(t, api, sourceB, 503)
}

// A job queued behind POST /replay sees the day that request loads.
func TestPostgresDayBehindDirectReplay(t *testing.T) {
	cases := []struct {
		name, content string
		want          dayEntry
	}{
		{"same input", dayContent, dayEntry{Status: "completed", Alerts: 2}},
		// The job fails with a conflict, but the day is in the database.
		{"different input", header + first + strings.Replace(second, "200", "201", 1),
			dayEntry{Status: "completed", Alerts: 2}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			api, _ := daysAPI(t)
			score, started, release := gated(scorer(t, scores, alerts))
			api.score = score
			direct := make(chan int)
			go func() {
				direct <- requestWithSource(t, api, "POST", "/replay", sourceA, day, tc.content).Code
			}()
			await(t, started)
			startDay(t, api, sourceA, 202)
			if got := listDays(t, api)[0]; got.Status != "scoring" {
				t.Fatal(got)
			}
			close(release)
			if code := <-direct; code != 200 {
				t.Fatal(code)
			}
			// The gate signals only once, so scoring a second time would time out in Wait.
			got := finished(t, api)
			if got.Status != tc.want.Status || got.Alerts != tc.want.Alerts || got.Error != tc.want.Error {
				t.Fatal(got)
			}
		})
	}
}

func TestPostgresCloseStopsQueuedJob(t *testing.T) {
	api, _ := daysAPI(t)
	score, started, release := gated(scorer(t, scores, alerts))
	api.score = score
	direct := make(chan int)
	go func() {
		direct <- requestWithSource(t, api, "POST", "/replay", sourceA, day, dayContent).Code
	}()
	await(t, started)
	startDay(t, api, sourceB, 202)
	done := make(chan struct{})
	go func() {
		api.Close()
		close(done)
	}()
	await(t, done) // POST /replay is still scoring.
	close(release)
	if code := <-direct; code != 200 {
		t.Fatal(code)
	}
	entries := listDays(t, api)
	if entries[0].Status != "completed" || entries[1].Status != "failed" {
		t.Fatal(entries)
	}
}

func TestPostgresDayLoadedByReplayIsCompleted(t *testing.T) {
	api, _ := daysAPI(t)
	api.score = scorer(t, scores, alerts)
	if r := request(t, api, "POST", "/replay", dayContent); r.Code != 200 {
		t.Fatal(r.Code, r.Body)
	}
	entries := listDays(t, api)
	want := catalogItem(sourceA, "").entry("completed")
	want.Alerts = 2
	if entries[0] != want || entries[1].Status != "ready" {
		t.Fatal(entries)
	}
	startDay(t, api, sourceA, 409)
}

func TestPostgresDayDatabaseFailure(t *testing.T) {
	api, _ := daysAPI(t)
	api.DB.Close()
	for _, body := range []string{
		string(investigateRequest(t, api, "GET", "/days", "", 500)),
		startDay(t, api, sourceA, 500),
	} {
		if body != "database operation failed\n" {
			t.Fatal(body)
		}
	}
	if api.days.scoring != (store.DayKey{}) {
		t.Fatal("a refused start left a day scoring")
	}
}
