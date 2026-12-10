package coursepreset

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/yz1qaq/asterflow/datasets"
)

// EnsureEvaluations imports the reproducible offline cases after their workspaces exist.
// Approval cases stay in the JSONL files for human-in-the-loop exercises.
func EnsureEvaluations(ctx context.Context, pool *pgxpool.Pool) error {
	for _, item := range []struct{ project, workspace string }{
		{"crossborder", "跨境电商运营平台"},
		{"insurance", "保险理赔与反欺诈平台"},
	} {
		file, err := datasets.Files.Open("backend/" + item.project + "-eval.jsonl")
		if err != nil {
			return err
		}
		name := item.project + "-offline-golden"
		err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtext($1))", name); err != nil {
				return err
			}
			var workspaceID, datasetID string
			if err := tx.QueryRow(ctx, "SELECT id::text FROM workspaces WHERE name=$1 ORDER BY created_at,id LIMIT 1", item.workspace).Scan(&workspaceID); err != nil {
				return err
			}
			err := tx.QueryRow(ctx, "SELECT id::text FROM eval_datasets WHERE workspace_id=$1 AND name=$2 ORDER BY created_at,id LIMIT 1", workspaceID, name).Scan(&datasetID)
			if errors.Is(err, pgx.ErrNoRows) {
				err = tx.QueryRow(ctx, "INSERT INTO eval_datasets(id,workspace_id,name) VALUES(gen_random_uuid(),$1,$2) RETURNING id::text", workspaceID, name).Scan(&datasetID)
			}
			if err != nil {
				return err
			}
			scanner := bufio.NewScanner(file)
			for scanner.Scan() {
				var record struct {
					Input, Expected string
					Approval        bool `json:"requires_approval"`
				}
				if err := json.Unmarshal(scanner.Bytes(), &record); err != nil {
					return err
				}
				if record.Approval {
					continue
				}
				_, err = tx.Exec(ctx, `INSERT INTO eval_cases(id,dataset_id,input,expected,metadata)
				SELECT gen_random_uuid(),$1::uuid,$2,$3,$4 WHERE NOT EXISTS(
					SELECT 1 FROM eval_cases WHERE dataset_id=$1::uuid AND input=$2)`, datasetID, record.Input, record.Expected, scanner.Text())
				if err != nil {
					return err
				}
			}
			return scanner.Err()
		})
		file.Close()
		if err != nil {
			return fmt.Errorf("seed %s: %w", name, err)
		}
	}
	return nil
}
