package replay

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

type ranked struct {
	row    int64
	minute int
	score  float64
}

func validate(output, day string, events map[int64]event, summary Summary) ([]ranked, error) {
	if summary.Rows != len(events) || summary.Reviews != min(len(events), 100) ||
		summary.Version != version || summary.PeakBytes < 0 {
		return nil, errors.New("unexpected scoring summary")
	}
	file, err := os.Open(filepath.Join(output, "scores.csv"))
	if err != nil {
		return nil, err
	}
	defer file.Close()
	reader := csv.NewReader(file)
	reader.ReuseRecord = true
	header, err := reader.Read()
	if err != nil || strings.Join(header, ",") != "row,time,score,model_version" {
		return nil, errors.New("invalid score schema")
	}
	ordered := make([]ranked, 0, len(events))
	for {
		fields, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		row, idErr := strconv.ParseInt(fields[0], 10, 64)
		score, scoreErr := strconv.ParseFloat(fields[2], 64)
		item, ok := events[row]
		if idErr != nil || !ok || scoreErr != nil || math.IsNaN(score) || score < 0 ||
			score > 1 || fields[3] != version {
			return nil, errors.New("invalid or duplicate score")
		}
		at, err := minute(fields[1], day)
		if err != nil || at != item.minute {
			return nil, errors.New("score timestamp differs from input")
		}
		delete(events, row)
		ordered = append(ordered, ranked{row, at, score})
	}
	if len(events) != 0 {
		return nil, errors.New("missing scores")
	}
	slices.SortFunc(ordered, func(a, b ranked) int {
		if a.score < b.score {
			return 1
		}
		if a.score > b.score {
			return -1
		}
		if a.minute != b.minute {
			return a.minute - b.minute
		}
		if a.row < b.row {
			return -1
		}
		if a.row > b.row {
			return 1
		}
		return 0
	})
	top := ordered[:summary.Reviews]
	if err := validateAlerts(filepath.Join(output, "alerts.json"), top); err != nil {
		return nil, err
	}
	return top, nil
}

func validateAlerts(path string, ordered []ranked) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var alerts []struct {
		Row     int64             `json:"row"`
		Rank    int               `json:"rank"`
		Score   float64           `json:"score"`
		Version string            `json:"model_version"`
		Drivers []json.RawMessage `json:"drivers"`
	}
	if err := json.Unmarshal(data, &alerts); err != nil || len(alerts) != len(ordered) {
		return errors.New("invalid alert count or schema")
	}
	for i, alert := range alerts {
		if alert.Row != ordered[i].row || alert.Rank != i+1 || alert.Score != ordered[i].score ||
			alert.Version != version || alert.Drivers == nil {
			return errors.New("alert order, score or explanation differs")
		}
	}
	var payload any
	if json.Unmarshal(data, &payload) != nil || hasLabel(payload) {
		return errors.New("unexpected label in analyst output")
	}
	return nil
}

func hasLabel(value any) bool {
	switch v := value.(type) {
	case map[string]any:
		for name, item := range v {
			key := strings.ToLower(name)
			if strings.Contains(key, "label") || strings.Contains(key, "laundering") || hasLabel(item) {
				return true
			}
		}
	case []any:
		for _, item := range v {
			if hasLabel(item) {
				return true
			}
		}
	}
	return false
}
