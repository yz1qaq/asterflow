// Package scenariodb persists small, synthetic classroom datasets in PostgreSQL.
// Each simulator owns its database. A state change and its replay receipt commit together.
package scenariodb

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Dataset contains one simulator's serializable business records.
type Dataset interface{ Snapshot() ([]byte, error) }
type Load func([]byte) (Dataset, http.Handler, error)

type Store struct {
	pool   *pgxpool.Pool
	load   Load
	writes map[string]bool
}

func Open(ctx context.Context, url string, seed []byte, load Load, writePaths ...string) (*Store, error) {
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, err
	}
	store := &Store{pool: pool, load: load, writes: make(map[string]bool)}
	for _, path := range writePaths {
		store.writes[path] = true
	}
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `CREATE TABLE IF NOT EXISTS scenario_state (
			singleton boolean PRIMARY KEY CHECK(singleton), data jsonb NOT NULL);
			CREATE TABLE IF NOT EXISTS command_receipts (
			operation text NOT NULL, key text NOT NULL, input jsonb NOT NULL, output jsonb NOT NULL,
			PRIMARY KEY(operation,key));`)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, "INSERT INTO scenario_state VALUES(true,$1::jsonb) ON CONFLICT DO NOTHING", seed)
		return err
	})
	if err != nil {
		pool.Close()
		return nil, err
	}
	return store, nil
}
func (s *Store) Close() { s.pool.Close() }

func (s *Store) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	if r.Method == http.MethodGet && r.URL.Path == "/healthz" {
		if err := s.pool.Ping(ctx); err != nil {
			http.Error(w, "database unavailable", 503)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"status":"ok"}`)
		return
	}
	var input []byte
	var cmd struct {
		Key    string `json:"idempotency_key"`
		DryRun bool   `json:"dry_run"`
	}
	write := r.Method == http.MethodPost && s.writes[r.URL.Path]
	if write {
		var err error
		input, err = io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
		if err != nil || json.Unmarshal(input, &cmd) != nil || cmd.Key == "" {
			http.Error(w, "valid JSON and idempotency_key required", http.StatusBadRequest)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(input))
	}
	// Hold the response until the business update and receipt are durable.
	out := httptest.NewRecorder()
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		query := "SELECT data FROM scenario_state WHERE singleton"
		if write && !cmd.DryRun {
			query += " FOR UPDATE"
		}
		var data []byte
		if err := tx.QueryRow(ctx, query).Scan(&data); err != nil {
			return err
		}
		if write && !cmd.DryRun {
			var same bool
			var previous []byte
			err := tx.QueryRow(ctx, "SELECT input=$3::jsonb,output FROM command_receipts WHERE operation=$1 AND key=$2", r.URL.Path, cmd.Key, input).Scan(&same, &previous)
			switch {
			case err == nil && !same:
				http.Error(out, "idempotency_key already used with different arguments", http.StatusConflict)
				return nil
			case err == nil:
				out.Header().Set("Content-Type", "application/json")
				out.Header().Set("X-Idempotent-Replay", "true")
				_, err = out.Write(previous)
				return err
			case !errors.Is(err, pgx.ErrNoRows):
				return err
			}
		}
		state, handler, err := s.load(data)
		if err != nil {
			return err
		}
		handler.ServeHTTP(out, r.WithContext(ctx))
		if !write || cmd.DryRun || out.Code != http.StatusOK {
			return nil
		}
		updated, err := state.Snapshot()
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, "UPDATE scenario_state SET data=$1::jsonb WHERE singleton", updated); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, "INSERT INTO command_receipts VALUES($1,$2,$3::jsonb,$4::jsonb)", r.URL.Path, cmd.Key, input, out.Body.Bytes())
		return err
	})
	if err != nil {
		log.Printf("scenario storage: %v", err)
		http.Error(w, "business database unavailable", 503)
		return
	}
	for key, values := range out.Header() {
		for _, value := range values {
			w.Header().Add(key, value)
		}
	}
	w.WriteHeader(out.Code)
	_, _ = w.Write(out.Body.Bytes())
}
