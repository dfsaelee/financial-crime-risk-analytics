package store

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestRowBlocksEncodingAndSparseIDs(t *testing.T) {
	b := make(rowBlocks)
	ids := []int64{0, 1, 7, 8, 4095, 4096, 8191, 1 << 40}
	for _, id := range ids {
		if err := b.add(id); err != nil {
			t.Fatalf("add(%d): %v", id, err)
		}
	}
	if err := b.add(-1); err == nil {
		t.Fatal("expected negative row ID error")
	}
	if got := b.sortedIDs(); !reflect.DeepEqual(got, []int64{0, 1, 1 << 28}) {
		t.Fatalf("unexpected block IDs: %v", got)
	}
	if got := b.setCount(); got != int64(len(ids)) {
		t.Fatalf("setCount=%d, want %d", got, len(ids))
	}
	for _, id := range ids {
		if !b.has(id) {
			t.Fatalf("missing row %d", id)
		}
	}
	for _, absent := range []int64{2, 6, 4094, 4097, (1 << 40) + 1} {
		if b.has(absent) {
			t.Fatalf("unexpected row %d", absent)
		}
	}
}

func TestSourceLockKeyValidation(t *testing.T) {
	k1, err := sourceLockKey(strings.Repeat("a", 64))
	if err != nil {
		t.Fatal(err)
	}
	k2, err := sourceLockKey(strings.Repeat("b", 64))
	if err != nil {
		t.Fatal(err)
	}
	if k1 == k2 {
		t.Fatal("expected different keys for different prefixes")
	}
	for _, bad := range []string{"", strings.Repeat("A", 64), strings.Repeat("a", 63), strings.Repeat("z", 64)} {
		if _, err := sourceLockKey(bad); err == nil {
			t.Fatalf("expected error for %q", bad)
		}
	}
}

func TestScanInputCSV(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "input.csv")
	content := expectedCSVHeader + "\n" +
		"44,2022-09-11 01:01,1:A,2:B,Euro,200,300,USD,ACH\n" +
		"4096,2022-09-11 01:02,2:B,3:C,USD,500,500,USD,Wire\n"
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	blocks, payments, err := scanInputCSV(path, map[int64]float64{4096: 0.9})
	if err != nil {
		t.Fatal(err)
	}
	if blocks.setCount() != 2 || !blocks.has(44) || !blocks.has(4096) {
		t.Fatalf("unexpected blocks: count=%d", blocks.setCount())
	}
	if len(payments) != 1 || payments[4096].sender != "2:B" || payments[4096].received != 500 || payments[4096].format != "Wire" {
		t.Fatalf("unexpected payments: %+v", payments)
	}
	if _, _, err := scanInputCSV(path, map[int64]float64{999: 0.5}); err == nil {
		t.Fatal("expected error for missing selected payment")
	}
}
