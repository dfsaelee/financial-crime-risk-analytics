package replay

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"financial-crime-risk-analytics/internal/store"
)

type catalogDay struct {
	Dataset string `json:"dataset"`
	Day     string `json:"day"`
	Source  string `json:"source_sha256"`
	File    string `json:"file"` // full path once loaded
	Rows    int    `json:"rows"`
}

func (d catalogDay) key() store.DayKey { return store.DayKey{Source: d.Source, Day: d.Day} }

type dayEntry struct {
	Dataset string `json:"dataset"`
	Day     string `json:"day"`
	Source  string `json:"source_sha256"`
	Rows    int    `json:"rows"`
	Status  string `json:"status"`
	Alerts  int    `json:"alerts"`
	Error   string `json:"error"`
}

func (d catalogDay) entry(status string) dayEntry {
	return dayEntry{Dataset: d.Dataset, Day: d.Day, Source: d.Source, Rows: d.Rows, Status: status}
}

// dayJobs is the catalog and the state of the single background replay.
type dayJobs struct {
	catalog []catalogDay // read-only after LoadDays
	ctx     context.Context
	cancel  context.CancelFunc
	running sync.WaitGroup

	// mu guards the fields below. It is never held while a day is scoring.
	mu      sync.Mutex
	scoring store.DayKey            // zero when idle
	failed  map[store.DayKey]string // message shown to the user
	closed  bool
}

// LoadDays reads the prepared day catalog. Call it once, before serving requests.
func (a *API) LoadDays(dir string) error {
	catalog, err := readCatalog(dir)
	if err != nil {
		return fmt.Errorf("day catalog %s: %w", filepath.Join(dir, "days.json"), err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.days = &dayJobs{catalog: catalog, ctx: ctx, cancel: cancel, failed: map[store.DayKey]string{}}
	return nil
}

func readCatalog(dir string) ([]catalogDay, error) {
	file, err := os.Open(filepath.Join(dir, "days.json"))
	if err != nil {
		return nil, err
	}
	defer file.Close()
	decoder := json.NewDecoder(file)
	decoder.DisallowUnknownFields()
	var catalog []catalogDay
	if err := decoder.Decode(&catalog); err != nil {
		return nil, fmt.Errorf("invalid JSON: %w", err)
	}
	if catalog == nil || decoder.Decode(&struct{}{}) != io.EOF {
		return nil, errors.New("invalid JSON: expected one list")
	}
	seen := make(map[store.DayKey]bool)
	for i, item := range catalog {
		invalid := func(problem string) error { return fmt.Errorf("entry %d: %s", i+1, problem) }
		if item.Dataset == "" {
			return nil, invalid("missing dataset")
		}
		if _, err := time.Parse(time.DateOnly, item.Day); err != nil {
			return nil, invalid("expected day YYYY-MM-DD")
		}
		if !isSHA256(item.Source) {
			return nil, invalid("expected lowercase source SHA-256")
		}
		if item.Rows < 1 {
			return nil, invalid("rows must be at least 1")
		}
		if seen[item.key()] {
			return nil, invalid("duplicate source and day")
		}
		seen[item.key()] = true
		// Both separators and drive letters are rejected on every platform.
		if item.File == "" || item.File == "." || item.File == ".." || strings.ContainsAny(item.File, `/\:`) {
			return nil, invalid("file must be a plain file name")
		}
		path := filepath.Join(dir, item.File)
		if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
			return nil, invalid("missing file " + item.File)
		}
		catalog[i].File = path
	}
	return catalog, nil
}

// Close cancels the background replay, waits for it and refuses new ones.
func (a *API) Close() {
	jobs := a.days
	if jobs == nil {
		return
	}
	jobs.mu.Lock()
	jobs.closed = true
	jobs.mu.Unlock()
	jobs.cancel()
	jobs.running.Wait()
}

func (a *API) serveDays(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.URL.Path == "/days" && r.Method == http.MethodGet:
		a.listDays(w, r)
	case r.URL.Path == "/days":
		http.Error(w, "expected GET", http.StatusMethodNotAllowed)
	case r.Method == http.MethodPost:
		a.startDay(w, r)
	default:
		http.Error(w, "expected POST", http.StatusMethodNotAllowed)
	}
}

func (a *API) listDays(w http.ResponseWriter, r *http.Request) {
	entries := []dayEntry{}
	jobs := a.days
	if jobs == nil {
		writeJSON(w, entries)
		return
	}
	// Read job state before the database: a job that finishes in between then
	// shows as scoring once more, never as ready.
	jobs.mu.Lock()
	scoring := jobs.scoring
	failed := maps.Clone(jobs.failed)
	jobs.mu.Unlock()

	keys := make([]store.DayKey, len(jobs.catalog))
	for i, item := range jobs.catalog {
		keys[i] = item.key()
	}
	completed, err := a.DB.Completed(r.Context(), keys)
	if err != nil {
		log.Printf("list days: %v", err)
		storeError(w, err)
		return
	}
	for _, item := range jobs.catalog {
		entry := item.entry("ready")
		alerts, done := completed[item.key()]
		message, hasFailed := failed[item.key()]
		switch {
		case item.key() == scoring:
			entry.Status = "scoring"
		case done:
			entry.Status, entry.Alerts = "completed", alerts
		case hasFailed:
			entry.Status, entry.Error = "failed", message
		}
		entries = append(entries, entry)
	}
	writeJSON(w, entries)
}

// requireJSON refuses other content types. JSON makes a browser preflight
// cross-site requests, which this API never allows.
func requireJSON(w http.ResponseWriter, r *http.Request) bool {
	contentType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || contentType != "application/json" {
		http.Error(w, "expected Content-Type application/json", http.StatusUnsupportedMediaType)
		return false
	}
	return true
}

func (a *API) startDay(w http.ResponseWriter, r *http.Request) {
	if !requireJSON(w, r) {
		return
	}
	var input struct {
		Day    string `json:"day"`
		Source string `json:"source_sha256"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10))
	decoder.DisallowUnknownFields()
	bad := decoder.Decode(&input) != nil || decoder.Decode(&struct{}{}) != io.EOF
	if _, err := time.Parse(time.DateOnly, input.Day); bad || err != nil || !isSHA256(input.Source) {
		http.Error(w, "expected a single JSON object with day and source_sha256", http.StatusBadRequest)
		return
	}
	item, found := a.days.find(store.DayKey{Source: input.Source, Day: input.Day})
	if !found {
		http.Error(w, "day is not in the catalog", http.StatusNotFound)
		return
	}
	if err := a.start(r.Context(), item); err != nil {
		var refused *httpError
		if !errors.As(err, &refused) {
			refused = storeFailure(err)
			log.Printf("start replay: %v", err)
		}
		http.Error(w, refused.message, refused.status)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	json.NewEncoder(w).Encode(item.entry("scoring"))
}

func (jobs *dayJobs) find(key store.DayKey) (catalogDay, bool) {
	if jobs != nil {
		for _, item := range jobs.catalog {
			if item.key() == key {
				return item, true
			}
		}
	}
	return catalogDay{}, false
}

// start launches the background replay. It holds jobs.mu across one indexed
// lookup so that no job can begin or finish between the checks and the launch.
func (a *API) start(ctx context.Context, item catalogDay) error {
	jobs := a.days
	jobs.mu.Lock()
	defer jobs.mu.Unlock()
	if jobs.closed {
		return failure(http.StatusServiceUnavailable, "server is shutting down")
	}
	if jobs.scoring != (store.DayKey{}) {
		return failure(http.StatusConflict, "another day is scoring")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	completed, err := a.DB.Completed(ctx, []store.DayKey{item.key()})
	if err != nil {
		return err
	}
	if _, done := completed[item.key()]; done {
		return failure(http.StatusConflict, "this day is completed")
	}
	jobs.scoring = item.key()
	delete(jobs.failed, item.key())
	jobs.running.Add(1)
	go a.runDay(item)
	return nil
}

func (a *API) runDay(item catalogDay) {
	jobs := a.days
	defer jobs.running.Done()
	var err error
	defer func() {
		// net/http recovers panics only in request goroutines; this one is ours.
		if p := recover(); p != nil {
			err = fmt.Errorf("panic: %v\n%s", p, debug.Stack())
		}
		jobs.finish(item, err)
	}()
	err = a.replayFile(jobs.ctx, item)
}

var errDayFile = errors.New("cannot open day file")

// replayFile runs the same path as POST /replay, one replay at a time.
func (a *API) replayFile(ctx context.Context, item catalogDay) error {
	select {
	case a.replaySlot() <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-a.replaySlot() }()
	// select picks at random when both cases are ready.
	if err := ctx.Err(); err != nil {
		return err
	}
	file, err := os.Open(item.File)
	if err != nil {
		return fmt.Errorf("%w: %w", errDayFile, err)
	}
	defer file.Close()
	_, err = a.replay(ctx, file, filepath.Join(a.Store, item.Source, item.Day), item.Day, item.Source)
	return err
}

func (jobs *dayJobs) finish(item catalogDay, err error) {
	if err != nil {
		detail := err
		var failed *httpError
		if errors.As(err, &failed) && failed.cause != nil {
			detail = fmt.Errorf("%s: %w", failed.message, failed.cause)
		}
		log.Printf("replay of %s %s failed: %v", item.Dataset, item.Day, detail)
	}
	jobs.mu.Lock()
	defer jobs.mu.Unlock()
	jobs.scoring = store.DayKey{}
	if err != nil {
		jobs.failed[item.key()] = publicMessage(err)
	}
}

// publicMessage keeps paths, scorer traces and database text out of the UI.
func publicMessage(err error) string {
	var failed *httpError
	switch {
	case errors.Is(err, errDayFile):
		return "The prepared day file could not be opened."
	case !errors.As(err, &failed):
		return "Replay failed. See the server log."
	case failed.status == http.StatusConflict: // fixed conflict messages only
		return failed.message
	case failed.status == http.StatusBadRequest:
		return "The prepared day file is not valid. See the server log."
	case failed.status == http.StatusBadGateway:
		return "Scoring failed. See the server log."
	default:
		return "Replay failed. See the server log."
	}
}
