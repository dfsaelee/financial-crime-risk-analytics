package replay

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const day = "2022-09-11"
const header = "row,time,sender,recipient,currency,amount,received,receiving_currency,format\n"
const first = "44,2022-09-11 01:01,1:A,2:B,Euro,200,300,USD,ACH\n"
const second = "2,2022-09-11 01:01,2:B,3:C,Euro,200,300,USD,ACH\n"
const scores = "row,time,score,model_version\n44,2022-09-11 01:01,0.5,flow-v1\n2,2022-09-11 01:01,0.5,flow-v1\n"
const alerts = `[{"row":2,"rank":1,"score":0.5,"model_version":"flow-v1","drivers":[]},{"row":44,"rank":2,"score":0.5,"model_version":"flow-v1","drivers":[]}]`

func request(t *testing.T, api *API, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("X-Source-SHA256", strings.Repeat("a", 64))
	req.Header.Set("X-Transaction-Day", day)
	response := httptest.NewRecorder()
	api.ServeHTTP(response, req)
	return response
}

func scorer(t *testing.T, scoreData, alertData string) func(context.Context, string, string, string, string) (Summary, error) {
	t.Helper()
	return func(_ context.Context, input, output, _ string, _ string) (Summary, error) {
		data, err := os.ReadFile(input)
		if err != nil || strings.Count(string(data), "\n") != 3 {
			t.Fatal("expected two unique input rows", err)
		}
		if err := os.Mkdir(output, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(output, "scores.csv"), []byte(scoreData), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(output, "alerts.json"), []byte(alertData), 0600); err != nil {
			t.Fatal(err)
		}
		return Summary{Rows: 2, Reviews: 2, Version: version, PeakBytes: 42}, nil
	}
}

func TestReplayRetryAndConflict(t *testing.T) {
	api := &API{Store: t.TempDir(), score: scorer(t, scores, alerts)}
	post := request(t, api, "POST", "/replay", header+first+second+first)
	if post.Code != http.StatusOK {
		t.Fatal(post.Code, post.Body)
	}
	restarted := &API{Store: api.Store, score: func(context.Context, string, string, string, string) (Summary, error) {
		t.Fatal("rescored a completed day")
		return Summary{}, nil
	}}
	retry := request(t, restarted, "POST", "/replay", header+second+first)
	var summary Summary
	if retry.Code != 200 || json.Unmarshal(retry.Body.Bytes(), &summary) != nil || !summary.Cached {
		t.Fatal(retry.Code, retry.Body)
	}
	conflict := request(t, restarted, "POST", "/replay", header+first+strings.Replace(second, "200", "201", 1))
	if conflict.Code != http.StatusConflict {
		t.Fatal(conflict.Code, conflict.Body)
	}
	got := request(t, restarted, "GET", "/alerts", "")
	if got.Code != 200 || got.Body.String() != alerts {
		t.Fatal(got.Code, got.Body)
	}
}

func TestBadInput(t *testing.T) {
	for _, body := range []string{
		header,
		header + strings.Replace(first, "01:01", "25:01", 1),
		header + first + strings.Replace(first, "200", "201", 1),
		strings.Replace(header, "format", "label", 1) + first,
		header + strings.Replace(first, "200", "-1", 1),
		header + strings.Replace(first, "1:A", "badaccount", 1),
		header + strings.Replace(first, "1:A", "01:A", 1),
		header + strings.Replace(first, "1:A", "1:", 1),
		header + strings.Replace(first, "44,", "+44,", 1),
		header + strings.Replace(first, "44,", "044,", 1),
		header + strings.Replace(first, ",200,", ",+200,", 1),
		header + strings.Replace(first, ",200,", ",0200,", 1),
	} {
		api := &API{Store: t.TempDir()}
		got := request(t, api, "POST", "/replay", body)
		if got.Code != http.StatusBadRequest {
			t.Fatal(got.Code, got.Body)
		}
	}
}

func TestOnValidatedFailureReturns502(t *testing.T) {
	storeDir := t.TempDir()
	api := &API{
		Store: storeDir,
		score: scorer(t, scores, alerts),
		onValidated: func(string, string, Summary) error {
			return errors.New("parity check failed")
		},
	}
	got := request(t, api, "POST", "/replay", header+first+second)
	if got.Code != http.StatusBadGateway || !strings.Contains(got.Body.String(), "post-validation check failed") {
		t.Fatalf("got %d %q", got.Code, got.Body.String())
	}
	if request(t, api, "GET", "/alerts", "").Code != http.StatusNotFound {
		t.Fatal("failed post-validation check published queue")
	}
	entries, err := os.ReadDir(filepath.Join(storeDir, strings.Repeat("a", 64)))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".replay-") {
			t.Fatalf("leftover staging directory: %s", entry.Name())
		}
	}
}

func TestFailureDoesNotPublish(t *testing.T) {
	cases := []struct{ name, scores, alerts string }{
		{"missing score", strings.Split(scores, "2,2022")[0], alerts},
		{"duplicate score", strings.Replace(scores, "44,", "2,", 1), alerts},
		{"nonfinite score", strings.Replace(scores, "0.5", "NaN", 1), alerts},
		{"wrong date", strings.Replace(scores, day, "2022-09-12", 1), alerts},
		{"wrong order", scores, strings.Replace(alerts, "2,", "44,", 1)},
		{"nested label", scores, strings.Replace(alerts, "[]", `[{"label":1}]`, 1)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			api := &API{Store: t.TempDir(), score: scorer(t, tc.scores, tc.alerts)}
			bad := request(t, api, "POST", "/replay", header+first+second)
			if bad.Code != 502 || request(t, api, "GET", "/alerts", "").Code != 404 {
				t.Fatal(bad.Code, bad.Body)
			}
			api.score = scorer(t, scores, alerts)
			if good := request(t, api, "POST", "/replay", header+first+second); good.Code != 200 {
				t.Fatal(good.Code, good.Body)
			}
		})
	}
}

func TestScorerFailure(t *testing.T) {
	api := &API{Store: t.TempDir(), score: func(context.Context, string, string, string, string) (Summary, error) {
		return Summary{}, errors.New("failed")
	}}
	got := request(t, api, "POST", "/replay", header+first+second)
	if got.Code != 502 || request(t, api, "GET", "/alerts", "").Code != 404 {
		t.Fatal(got.Code, got.Body)
	}
}
