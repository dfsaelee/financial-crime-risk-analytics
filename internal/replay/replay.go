// Package replay hosts a local, complete-day scoring boundary.
package replay

import (
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"financial-crime-risk-analytics/internal/store"
)

const version = "flow-v1"

var accountPattern = regexp.MustCompile(`^(?:0|[1-9][0-9]*):[^:\s]+$`)

func isCanonicalUint(s string) bool {
	if s == "" {
		return false
	}
	if s == "0" {
		return true
	}
	if s[0] < '1' || s[0] > '9' {
		return false
	}
	for i := 1; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

type Summary struct {
	Rows      int    `json:"rows"`
	Reviews   int    `json:"reviews"`
	Version   string `json:"model_version"`
	PeakBytes int64  `json:"peak_bytes"`
	Cached    bool   `json:"retry_cached"`
	InputSHA  string `json:"input_sha256"`
}

type API struct {
	DB          *store.Store
	Store       string
	Python      string
	Package     string
	mu          sync.Mutex
	score       func(context.Context, string, string, string, string) (Summary, error)
	onValidated func(input, output string, summary Summary) error
}

func (a *API) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	source := r.Header.Get("X-Source-SHA256")
	day := r.Header.Get("X-Transaction-Day")
	if a.DB != nil && (strings.HasPrefix(r.URL.Path, "/alerts/") ||
		(r.URL.Path == "/alerts" && source == "" && day == "")) {
		a.investigate(w, r)
		return
	}
	if _, err := hex.DecodeString(source); err != nil || len(source) != 64 || source != strings.ToLower(source) {
		http.Error(w, "expected lowercase source SHA-256", http.StatusBadRequest)
		return
	}
	if _, err := time.Parse(time.DateOnly, day); err != nil {
		http.Error(w, "expected transaction day YYYY-MM-DD", http.StatusBadRequest)
		return
	}
	dir := filepath.Join(a.Store, source, day)
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/alerts":
		if a.DB != nil {
			queue, err := a.DB.Queue(r.Context(), source, day)
			if err != nil {
				storeError(w, err)
				return
			}
			writeJSON(w, queue)
			return
		}
		data, err := os.ReadFile(filepath.Join(dir, "alerts.json"))
		if errors.Is(err, os.ErrNotExist) {
			http.Error(w, "day not finalized", http.StatusNotFound)
			return
		}
		if err != nil {
			http.Error(w, "cannot read alerts", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write(data)
	case r.Method == http.MethodPost && r.URL.Path == "/replay":
		a.mu.Lock()
		defer a.mu.Unlock()
		a.replay(w, r, dir, day, source)
	default:
		http.NotFound(w, r)
	}
}

func (a *API) replay(w http.ResponseWriter, r *http.Request, dir, day, source string) {
	started := time.Now()
	parent := filepath.Dir(dir)
	if err := os.MkdirAll(parent, 0700); err != nil {
		http.Error(w, "cannot create store", 500)
		return
	}
	stage, err := os.MkdirTemp(parent, ".replay-")
	if err != nil {
		http.Error(w, "cannot create staging directory", 500)
		return
	}
	defer os.RemoveAll(stage)
	input := filepath.Join(stage, "input.csv")
	events, digest, err := ingest(http.MaxBytesReader(w, r.Body, 1<<30), input, day)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	var manifest store.Run
	if a.DB != nil {
		if a.completed(w, r.Context(), source, day, digest) {
			return
		}
		// Fast-fail cross-day duplicate rows before invoking Python; Publish rechecks under lock.
		if err := a.DB.HasRowOverlap(r.Context(), source, input); err != nil {
			storeError(w, err)
			return
		}
		// Validate manifest before running Python so a bad package fails immediately with a clear message.
		manifest, err = a.runMetadata(source, day, Summary{InputSHA: digest}, started)
		if err != nil {
			http.Error(w, "invalid model manifest: "+err.Error(), http.StatusInternalServerError)
			return
		}
	} else if saved, err := os.ReadFile(filepath.Join(dir, "summary.json")); err == nil {
		var summary Summary
		if json.Unmarshal(saved, &summary) != nil || summary.Version != version {
			http.Error(w, "invalid saved summary", 500)
			return
		}
		if summary.InputSHA != digest {
			http.Error(w, "conflicting replay for completed day", http.StatusConflict)
			return
		}
		summary.Cached = true
		send(w, summary)
		return
	} else if !errors.Is(err, os.ErrNotExist) {
		http.Error(w, "cannot read replay status", 500)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Minute)
	defer cancel()
	output := filepath.Join(stage, "output")
	score := a.score
	if score == nil {
		score = a.runPython
	}
	summary, err := score(ctx, input, output, day, source)
	if err != nil {
		http.Error(w, "scorer failed: "+err.Error(), 502)
		return
	}
	top, err := validate(output, day, events, summary)
	if err != nil {
		http.Error(w, "invalid scorer output: "+err.Error(), 502)
		return
	}
	summary.InputSHA = digest
	summary.Cached = false
	if a.onValidated != nil {
		if err := a.onValidated(input, output, summary); err != nil {
			http.Error(w, "post-validation check failed: "+err.Error(), http.StatusBadGateway)
			return
		}
	}
	if a.DB != nil {
		selected := make([]store.SelectedScore, len(top))
		for i, item := range top {
			selected[i] = store.SelectedScore{Row: item.row, Score: item.score}
		}
		manifest.Version = summary.Version
		manifest.Rows = summary.Rows
		manifest.Reviews = summary.Reviews
		manifest.PeakBytes = summary.PeakBytes
		err = a.DB.Publish(ctx, manifest, input, output, selected)
		if errors.Is(err, store.ErrRowConflict) {
			storeError(w, err)
			return
		}
		if errors.Is(err, store.ErrConflict) && a.completed(w, ctx, source, day, digest) {
			return
		}
		if err != nil {
			storeError(w, err)
			return
		}
		send(w, summary)
		return
	}
	data, err := json.Marshal(summary)
	if err != nil || os.WriteFile(filepath.Join(output, "summary.json"), data, 0600) != nil ||
		ctx.Err() != nil || os.Rename(output, dir) != nil {
		http.Error(w, "cannot publish replay", 500)
		return
	}
	send(w, summary)
}

func send(w http.ResponseWriter, summary Summary) {
	writeJSON(w, summary)
}

func writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(value)
}

func (a *API) completed(w http.ResponseWriter, ctx context.Context, source, day, digest string) bool {
	run, err := a.DB.Find(ctx, source, day)
	if errors.Is(err, store.ErrNotFound) {
		return false
	}
	if err != nil {
		storeError(w, err)
	} else if run.Input != digest || run.Version != version {
		http.Error(w, "conflicting replay for completed day", http.StatusConflict)
	} else {
		send(w, Summary{Rows: run.Rows, Reviews: run.Reviews, Version: run.Version,
			PeakBytes: run.PeakBytes, InputSHA: run.Input, Cached: true})
	}
	return true
}

func (a *API) runMetadata(source, day string, summary Summary, started time.Time) (store.Run, error) {
	data, err := os.ReadFile(filepath.Join(a.Package, "manifest.json"))
	if err != nil {
		return store.Run{}, err
	}
	var manifest struct {
		Version string          `json:"version"`
		Hash    string          `json:"model_sha256"`
		Policy  json.RawMessage `json:"policy"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		return store.Run{}, err
	}
	if _, err := hex.DecodeString(manifest.Hash); err != nil || len(manifest.Hash) != 64 ||
		manifest.Version != version || len(manifest.Policy) == 0 {
		return store.Run{}, errors.New("invalid model manifest")
	}
	return store.Run{Source: source, Day: day, Input: summary.InputSHA, Version: summary.Version,
		ModelHash: manifest.Hash, Policy: manifest.Policy, Rows: summary.Rows,
		Reviews: summary.Reviews, PeakBytes: summary.PeakBytes, Started: started}, nil
}

func (a *API) runPython(ctx context.Context, input, output, day, source string) (Summary, error) {
	cmd := exec.CommandContext(ctx, a.Python, filepath.Join(a.Package, "score_day.py"),
		"--input", input, "--output", output, "--day", day, "--source-sha256", source)
	data, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return Summary{}, ctx.Err()
		}
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return Summary{}, fmt.Errorf("%w: %.512s", err, exit.Stderr)
		}
		return Summary{}, err
	}
	var summary Summary
	err = json.Unmarshal(data, &summary)
	return summary, err
}

type event struct {
	minute int
	digest [32]byte
}

func minute(value, day string) (int, error) {
	if len(value) != 16 || value[:10] != day || value[10] != ' ' || value[13] != ':' {
		return 0, errors.New("unexpected transaction timestamp")
	}
	for _, i := range []int{11, 12, 14, 15} {
		if value[i] < '0' || value[i] > '9' {
			return 0, errors.New("invalid transaction minute")
		}
	}
	hour, _ := strconv.Atoi(value[11:13])
	min, _ := strconv.Atoi(value[14:])
	if hour > 23 || min > 59 {
		return 0, errors.New("invalid transaction minute")
	}
	return hour*60 + min, nil
}

func ingest(body io.Reader, path, day string) (map[int64]event, string, error) {
	reader := csv.NewReader(body)
	reader.ReuseRecord = true
	header, err := reader.Read()
	if err != nil || strings.Join(header, ",") != "row,time,sender,recipient,currency,amount,received,receiving_currency,format" {
		return nil, "", errors.New("expected normalized, unlabeled CSV")
	}
	file, err := os.Create(path)
	if err != nil {
		return nil, "", err
	}
	defer file.Close()
	writer := csv.NewWriter(file)
	if err := writer.Write(header); err != nil {
		return nil, "", err
	}
	events := make(map[int64]event)
	var ids []int64
	for {
		record, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, "", err
		}
		if !isCanonicalUint(record[0]) {
			return nil, "", errors.New("invalid row ID")
		}
		row, e := strconv.ParseInt(record[0], 10, 64)
		if e != nil || row < 0 {
			return nil, "", errors.New("invalid row ID")
		}
		at, err := minute(record[1], day)
		if err != nil {
			return nil, "", err
		}
		if !accountPattern.MatchString(record[2]) || !accountPattern.MatchString(record[3]) {
			return nil, "", errors.New("expected normalized bank:account")
		}
		for _, field := range record[2:] {
			if strings.TrimSpace(field) == "" || strings.ContainsAny(field, ",\r\n") {
				return nil, "", errors.New("empty or malformed field")
			}
		}
		for _, field := range record[5:7] {
			if !isCanonicalUint(field) {
				return nil, "", errors.New("invalid amount in millionths")
			}
			if value, err := strconv.ParseInt(field, 10, 64); err != nil || value < 0 {
				return nil, "", errors.New("invalid amount in millionths")
			}
		}
		item := event{at, sha256.Sum256([]byte(strings.Join(record, ",")))}
		if earlier, found := events[row]; found {
			if earlier != item {
				return nil, "", errors.New("conflicting transaction ID")
			}
			continue
		}
		events[row] = item
		ids = append(ids, row)
		if err := writer.Write(record); err != nil {
			return nil, "", err
		}
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		return nil, "", err
	}
	if len(ids) == 0 {
		return nil, "", errors.New("empty day")
	}
	// A retry can deliver the same transactions in a different order.
	slices.Sort(ids)
	hash := sha256.New()
	for _, id := range ids {
		item := events[id]
		hash.Write(item.digest[:])
	}
	return events, hex.EncodeToString(hash.Sum(nil)), nil
}
