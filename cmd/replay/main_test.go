package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"financial-crime-risk-analytics/internal/replay"
)

func TestPackagedPythonReplay(t *testing.T) {
	pkg := os.Getenv("REPLAY_PACKAGE")
	if pkg == "" {
		t.Skip("set REPLAY_PACKAGE to a trusted flow-v1 package")
	}
	dir := t.TempDir()
	fixture := filepath.Join(dir, "input.csv")
	const transactions = "row,time,sender,recipient,currency,amount,received,receiving_currency,format\n" +
		"91,2022-09-11 00:01,1:A,2:B,USD,1000000,1000000,USD,ACH\n" +
		"5,2022-09-11 00:02,2:B,3:C,USD,1000000,1000000,USD,ACH\n" +
		"91,2022-09-11 00:01,1:A,2:B,USD,1000000,1000000,USD,ACH\n"
	if err := os.WriteFile(fixture, []byte(transactions), 0600); err != nil {
		t.Fatal(err)
	}
	handler := func() *replay.API {
		return &replay.API{Store: dir, Python: "python", Package: pkg}
	}
	alerts := filepath.Join(dir, "response.json")
	if err := exercise(handler, fixture, "2022-09-11", strings.Repeat("a", 64), alerts); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(alerts)
	if err != nil {
		t.Fatal(err)
	}
	var reviews []struct {
		Row     int            `json:"row"`
		History map[string]int `json:"earlier_same_day"`
	}
	if err := json.Unmarshal(data, &reviews); err != nil || len(reviews) != 2 {
		t.Fatal(err, string(data))
	}
	for _, r := range reviews {
		if r.Row == 5 && r.History["sender_received"] != 1 {
			t.Fatal("duplicate payment contributed to history more than once")
		}
	}
}
