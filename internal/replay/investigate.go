package replay

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"financial-crime-risk-analytics/internal/store"
)

func storeFailure(err error) *httpError {
	switch {
	case errors.Is(err, store.ErrNotFound):
		return &httpError{http.StatusNotFound, err.Error(), err}
	case errors.Is(err, store.ErrConflict), errors.Is(err, store.ErrRowConflict):
		return &httpError{http.StatusConflict, err.Error(), err}
	default:
		return &httpError{http.StatusInternalServerError, "database operation failed", err}
	}
}

func storeError(w http.ResponseWriter, err error) {
	failed := storeFailure(err)
	http.Error(w, failed.message, failed.status)
}

func (a *API) investigate(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/alerts" {
		if r.Method != http.MethodGet {
			http.Error(w, "expected GET", http.StatusMethodNotAllowed)
			return
		}
		a.list(w, r)
		return
	}
	raw, suffix, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/alerts/"), "/")
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		http.Error(w, "expected a positive alert ID", http.StatusBadRequest)
		return
	}
	switch {
	case suffix == "" && r.Method == http.MethodGet:
		detail, err := a.DB.Detail(r.Context(), id)
		if err != nil {
			storeError(w, err)
			return
		}
		writeJSON(w, detail)
	case suffix == "decisions" && r.Method == http.MethodPost:
		a.decide(w, r, id)
	default:
		http.NotFound(w, r)
	}
}

func (a *API) list(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	day, status := query.Get("day"), query.Get("status")
	if day != "" {
		if _, err := time.Parse(time.DateOnly, day); err != nil {
			http.Error(w, "expected day YYYY-MM-DD", 400)
			return
		}
	}
	switch status {
	case "", "open", "reviewed", "dismissed", "escalated":
	default:
		http.Error(w, "unknown status", 400)
		return
	}
	limit, offset := 50, 0
	for name, values := range query {
		if len(values) != 1 || values[0] == "" {
			http.Error(w, "expected one value per filter", 400)
			return
		}
		if name == "day" || name == "status" {
			continue
		}
		n, err := strconv.ParseInt(values[0], 10, 32)
		if err != nil || n < 0 || (name != "limit" && name != "offset") {
			http.Error(w, "invalid pagination or filter", 400)
			return
		}
		if name == "limit" {
			limit = int(n)
		} else {
			offset = int(n)
		}
	}
	if limit < 1 || limit > 100 {
		http.Error(w, "limit must be between 1 and 100", 400)
		return
	}
	page, err := a.DB.List(r.Context(), day, status, limit, offset)
	if err != nil {
		storeError(w, err)
		return
	}
	writeJSON(w, page)
}

func (a *API) decide(w http.ResponseWriter, r *http.Request, id int64) {
	if !requireJSON(w, r) {
		return
	}
	var input struct {
		Action string `json:"action"`
		Note   string `json:"note"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<10))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || decoder.Decode(&struct{}{}) != io.EOF {
		http.Error(w, "expected a single JSON object with action and note", 400)
		return
	}
	input.Note = strings.TrimSpace(input.Note)
	if input.Note == "" || utf8.RuneCountInString(input.Note) > 2000 || strings.ContainsRune(input.Note, 0) {
		http.Error(w, "note must contain 1–2000 characters", 400)
		return
	}
	switch input.Action {
	case "review", "dismiss", "escalate":
	default:
		http.Error(w, "expected review, dismiss or escalate", 400)
		return
	}
	result, err := a.DB.Decide(r.Context(), id, input.Action, input.Note)
	if err != nil {
		storeError(w, err)
		return
	}
	writeJSON(w, result)
}
