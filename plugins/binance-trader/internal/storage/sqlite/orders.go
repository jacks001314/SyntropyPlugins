// Package sqlite owns the Binance plugin's durable business database.
package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"binance_trader/internal/jobs"
	"binance_trader/internal/oms"
	"binance_trader/internal/safety"
	_ "modernc.org/sqlite"
)

const schemaVersion = 3

type Store struct{ db *sql.DB }

func Open(path string) (*Store, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, errors.New("SQLite database path is required")
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(absolute), 0o700); err != nil {
		return nil, err
	}
	database, err := sql.Open("sqlite", absolute)
	if err != nil {
		return nil, err
	}
	database.SetMaxOpenConns(1)
	store := &Store{db: database}
	if err := store.migrate(context.Background()); err != nil {
		_ = database.Close()
		return nil, err
	}
	return store, nil
}

func (s *Store) migrate(ctx context.Context) error {
	statements := []string{
		`PRAGMA journal_mode=WAL`, `PRAGMA foreign_keys=ON`, `PRAGMA busy_timeout=5000`,
		`CREATE TABLE IF NOT EXISTS schema_meta (singleton INTEGER PRIMARY KEY CHECK(singleton=1), version INTEGER NOT NULL)`,
		`INSERT OR IGNORE INTO schema_meta(singleton,version) VALUES(1,0)`,
	}
	for _, statement := range statements {
		if _, err := s.db.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("initialize SQLite: %w", err)
		}
	}
	var version int
	if err := s.db.QueryRowContext(ctx, `SELECT version FROM schema_meta WHERE singleton=1`).Scan(&version); err != nil {
		return err
	}
	if version > schemaVersion {
		return fmt.Errorf("database schema %d is newer than supported %d", version, schemaVersion)
	}
	if version < 1 {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if _, err = tx.ExecContext(ctx, `CREATE TABLE orders (
			idempotency_key TEXT PRIMARY KEY,
			exchange_id TEXT NOT NULL,
			symbol TEXT NOT NULL,
			side TEXT NOT NULL,
			notional_usd REAL NOT NULL,
			state TEXT NOT NULL,
			reason TEXT NOT NULL,
			intent_json BLOB NOT NULL,
			updated_at_ns INTEGER NOT NULL
		)`); err != nil {
			return fmt.Errorf("create orders: %w", err)
		}
		if _, err = tx.ExecContext(ctx, `UPDATE schema_meta SET version=1 WHERE singleton=1`); err != nil {
			return err
		}
		if err = tx.Commit(); err != nil {
			return err
		}
	}
	if version < 2 {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if _, err = tx.ExecContext(ctx, `CREATE TABLE runtime_state (
			key TEXT PRIMARY KEY,
			value_json BLOB NOT NULL
		)`); err != nil {
			return fmt.Errorf("create runtime state: %w", err)
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO runtime_state(key,value_json) VALUES('kill_switch','{"killed":false}')`); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE schema_meta SET version=2 WHERE singleton=1`); err != nil {
			return err
		}
		if err = tx.Commit(); err != nil {
			return err
		}
	}
	if version < 3 {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if _, err = tx.ExecContext(ctx, `CREATE TABLE jobs (
			id TEXT PRIMARY KEY,
			kind TEXT NOT NULL,
			resource_uri TEXT NOT NULL,
			state TEXT NOT NULL,
			result_json BLOB,
			error TEXT NOT NULL,
			created_at_ns INTEGER NOT NULL,
			updated_at_ns INTEGER NOT NULL
		)`); err != nil {
			return fmt.Errorf("create jobs: %w", err)
		}
		if _, err = tx.ExecContext(ctx, `UPDATE schema_meta SET version=3 WHERE singleton=1`); err != nil {
			return err
		}
		if err = tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) Get(ctx context.Context, key string) (oms.Order, error) {
	var order oms.Order
	var intent []byte
	var updated int64
	err := s.db.QueryRowContext(ctx, `SELECT exchange_id,symbol,side,notional_usd,state,reason,intent_json,updated_at_ns FROM orders WHERE idempotency_key=?`, key).Scan(&order.ExchangeID, &order.Intent.Symbol, &order.Intent.Side, &order.Intent.NotionalUSD, &order.State, &order.Reason, &intent, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return oms.Order{}, oms.ErrNotFound
	}
	if err != nil {
		return oms.Order{}, err
	}
	if err = json.Unmarshal(intent, &order.Intent); err != nil {
		return oms.Order{}, fmt.Errorf("decode persisted intent: %w", err)
	}
	order.IdempotencyKey = key
	order.UpdatedAt = time.Unix(0, updated).UTC()
	return order, nil
}

func (s *Store) Create(ctx context.Context, order oms.Order) error {
	intent, err := json.Marshal(order.Intent)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO orders(idempotency_key,exchange_id,symbol,side,notional_usd,state,reason,intent_json,updated_at_ns) VALUES(?,?,?,?,?,?,?,?,?)`, order.IdempotencyKey, order.ExchangeID, order.Intent.Symbol, order.Intent.Side, order.Intent.NotionalUSD, order.State, order.Reason, intent, order.UpdatedAt.UnixNano())
	return err
}

func (s *Store) Update(ctx context.Context, order oms.Order) error {
	intent, err := json.Marshal(order.Intent)
	if err != nil {
		return err
	}
	result, err := s.db.ExecContext(ctx, `UPDATE orders SET exchange_id=?,symbol=?,side=?,notional_usd=?,state=?,reason=?,intent_json=?,updated_at_ns=? WHERE idempotency_key=?`, order.ExchangeID, order.Intent.Symbol, order.Intent.Side, order.Intent.NotionalUSD, order.State, order.Reason, intent, order.UpdatedAt.UnixNano(), order.IdempotencyKey)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected != 1 {
		return oms.ErrNotFound
	}
	return nil
}

func (s *Store) ListUnknown(ctx context.Context) ([]oms.Order, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT idempotency_key,exchange_id,symbol,side,notional_usd,state,reason,intent_json,updated_at_ns FROM orders WHERE state=? ORDER BY updated_at_ns,idempotency_key`, oms.Unknown)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []oms.Order
	for rows.Next() {
		var order oms.Order
		var intent []byte
		var updated int64
		if err := rows.Scan(&order.IdempotencyKey, &order.ExchangeID, &order.Intent.Symbol, &order.Intent.Side, &order.Intent.NotionalUSD, &order.State, &order.Reason, &intent, &updated); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(intent, &order.Intent); err != nil {
			return nil, fmt.Errorf("decode persisted intent: %w", err)
		}
		order.UpdatedAt = time.Unix(0, updated).UTC()
		result = append(result, order)
	}
	return result, rows.Err()
}

func (s *Store) HasUnknown(ctx context.Context) (bool, error) {
	var exists int
	if err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM orders WHERE state=?)`, oms.Unknown).Scan(&exists); err != nil {
		return false, err
	}
	return exists != 0, nil
}

func (s *Store) SchemaVersion(ctx context.Context) (int, error) {
	var version int
	err := s.db.QueryRowContext(ctx, `SELECT version FROM schema_meta WHERE singleton=1`).Scan(&version)
	return version, err
}

func (s *Store) LoadKillSwitch(ctx context.Context) (safety.State, error) {
	var data []byte
	if err := s.db.QueryRowContext(ctx, `SELECT value_json FROM runtime_state WHERE key='kill_switch'`).Scan(&data); err != nil {
		return safety.State{}, err
	}
	var state safety.State
	if err := json.Unmarshal(data, &state); err != nil {
		return safety.State{}, fmt.Errorf("decode kill switch state: %w", err)
	}
	return state, nil
}

func (s *Store) SaveKillSwitch(ctx context.Context, state safety.State) error {
	data, err := json.Marshal(state)
	if err != nil {
		return err
	}
	result, err := s.db.ExecContext(ctx, `UPDATE runtime_state SET value_json=? WHERE key='kill_switch'`, data)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected != 1 {
		return errors.New("kill switch state is missing")
	}
	return nil
}

func (s *Store) DailyRiskUSD(ctx context.Context, now time.Time) (float64, error) {
	utc := now.UTC()
	dayStart := time.Date(utc.Year(), utc.Month(), utc.Day(), 0, 0, 0, 0, time.UTC)
	var total float64
	err := s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(notional_usd),0) FROM orders WHERE updated_at_ns>=? AND state IN (?,?)`, dayStart.UnixNano(), oms.Accepted, oms.Unknown).Scan(&total)
	return total, err
}

func (s *Store) SaveJob(ctx context.Context, job jobs.Job) error {
	var result []byte
	var err error
	if job.Result != nil {
		result, err = json.Marshal(job.Result)
		if err != nil {
			return fmt.Errorf("encode job result: %w", err)
		}
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO jobs(id,kind,resource_uri,state,result_json,error,created_at_ns,updated_at_ns) VALUES(?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET kind=excluded.kind,resource_uri=excluded.resource_uri,state=excluded.state,result_json=excluded.result_json,error=excluded.error,created_at_ns=excluded.created_at_ns,updated_at_ns=excluded.updated_at_ns`,
		job.ID, job.Kind, job.ResourceURI, job.State, result, job.Error, job.CreatedAt.UnixNano(), job.UpdatedAt.UnixNano())
	return err
}

func (s *Store) ListJobs(ctx context.Context) ([]jobs.Job, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id,kind,resource_uri,state,result_json,error,created_at_ns,updated_at_ns FROM jobs ORDER BY created_at_ns,id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []jobs.Job
	for rows.Next() {
		var job jobs.Job
		var encoded []byte
		var created, updated int64
		if err := rows.Scan(&job.ID, &job.Kind, &job.ResourceURI, &job.State, &encoded, &job.Error, &created, &updated); err != nil {
			return nil, err
		}
		if len(encoded) > 0 {
			if err := json.Unmarshal(encoded, &job.Result); err != nil {
				return nil, fmt.Errorf("decode job %s result: %w", job.ID, err)
			}
		}
		job.CreatedAt = time.Unix(0, created).UTC()
		job.UpdatedAt = time.Unix(0, updated).UTC()
		result = append(result, job)
	}
	return result, rows.Err()
}
func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

var _ oms.Store = (*Store)(nil)
var _ safety.Store = (*Store)(nil)
var _ jobs.Store = (*Store)(nil)
