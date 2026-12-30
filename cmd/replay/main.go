// Command replay serves a local replay API or exercises it with a full-day fixture.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"os/signal"
	"syscall"
	"time"

	"financial-crime-risk-analytics/internal/replay"
	"financial-crime-risk-analytics/internal/store"
)

func main() {
	script := flag.String("package", "", "trusted model package directory")
	directory := flag.String("store", "", "local replay store or PostgreSQL staging directory")
	python := flag.String("python", "python", "Python executable")
	day := flag.String("day", "", "fixture transaction day")
	source := flag.String("source-sha256", "", "original source file SHA-256")
	fixture := flag.String("fixture", "", "unlabeled full-day CSV for a two-request replay")
	alerts := flag.String("alerts", "", "save the fixture's GET /alerts response here")
	days := flag.String("days", "", "prepared day catalog for replay from the UI (needs DATABASE_URL)")
	flag.Parse()
	if *script == "" || *directory == "" {
		log.Fatal("provide -package and -store")
	}
	var db *store.Store
	if url := os.Getenv("DATABASE_URL"); url != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		var err error
		db, err = store.Open(ctx, url)
		cancel()
		if err != nil {
			log.Fatal(err)
		}
		defer db.Close()
	} else if *fixture == "" {
		log.Print("file-only replay mode. Set DATABASE_URL to enable investigations")
	}
	if *days != "" && db == nil {
		log.Fatal("-days needs DATABASE_URL")
	}
	handler := func() *replay.API {
		return &replay.API{Store: *directory, Python: *python, Package: *script, DB: db}
	}
	if *fixture == "" {
		api := handler()
		if *days != "" {
			if err := api.LoadDays(*days); err != nil {
				log.Fatal(err)
			}
		}
		// Deferred after db.Close, so a running job stops before the database closes.
		defer api.Close()
		server := &http.Server{Addr: "127.0.0.1:8080", Handler: api, ReadHeaderTimeout: 5 * time.Second}
		sigCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		errCh := make(chan error, 1)
		go func() {
			errCh <- server.ListenAndServe()
		}()
		select {
		case err := <-errCh:
			if !errors.Is(err, http.ErrServerClosed) {
				log.Fatal(err)
			}
		case <-sigCtx.Done():
			log.Print("shutting down review API")
			api.Close()
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			if err := server.Shutdown(shutdownCtx); err != nil {
				log.Printf("shutdown error: %v", err)
			}
		}
		return
	}
	if *day == "" || *source == "" || *alerts == "" {
		log.Fatal("fixture mode requires -day, -source-sha256 and -alerts")
	}
	if err := exercise(handler, *fixture, *day, *source, *alerts); err != nil {
		log.Fatal(err)
	}
}

func exercise(handler func() *replay.API, fixture, day, source, alerts string) error {
	var first replay.Summary
	for attempt := 0; attempt < 2; attempt++ {
		server := httptest.NewServer(handler())
		defer server.Close()
		file, err := os.Open(fixture)
		if err != nil {
			return err
		}
		data, err := request(server, http.MethodPost, "/replay", day, source, file)
		file.Close()
		if err != nil {
			return err
		}
		var summary replay.Summary
		if err := json.Unmarshal(data, &summary); err != nil {
			return err
		}
		if attempt == 0 {
			first = summary
			server.Close()
			continue
		}
		if !summary.Cached {
			return fmt.Errorf("retry did not reuse completed day")
		}
		summary.Cached = first.Cached
		if summary != first {
			return fmt.Errorf("retry summary changed")
		}
		data, err = request(server, http.MethodGet, "/alerts", day, source, nil)
		if err != nil {
			return err
		}
		if err := os.WriteFile(alerts, data, 0600); err != nil {
			return err
		}
	}
	return json.NewEncoder(os.Stdout).Encode(struct {
		replay.Summary
		Replayed    bool `json:"replayed"`
		RetryCached bool `json:"retry_cached"`
	}{first, !first.Cached, true})
}

func request(server *httptest.Server, method, path, day, source string, body io.Reader) ([]byte, error) {
	req, err := http.NewRequest(method, server.URL+path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Source-SHA256", source)
	req.Header.Set("X-Transaction-Day", day)
	if body != nil {
		req.Header.Set("Content-Type", "text/csv")
	}
	resp, err := server.Client().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s %s: %.1024s", path, resp.Status, data)
	}
	return data, nil
}
