// Package mysqlx opens instrumented MySQL connection pools.
package mysqlx

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/XSAM/otelsql"
	"github.com/go-sql-driver/mysql"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"go.opentelemetry.io/otel/attribute"
)

// Open returns a traced pool, registers go_sql_* pool metrics labelled
// db_name=name, and waits up to 30s for MySQL to accept connections.
func Open(ctx context.Context, dsn, name string, reg prometheus.Registerer) (*sql.DB, error) {
	db, err := otelsql.Open("mysql", dsn, otelsql.WithAttributes(attribute.String("db.system.name", "mysql")))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(20)
	db.SetMaxIdleConns(10)
	db.SetConnMaxLifetime(5 * time.Minute)

	if err := reg.Register(collectors.NewDBStatsCollector(db, name)); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := pingUntil(ctx, db, 30*time.Second); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

func pingUntil(ctx context.Context, db *sql.DB, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	for {
		err := db.PingContext(ctx)
		if err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("mysql not reachable: %w", err)
		case <-time.After(time.Second):
		}
	}
}

// IsDuplicateKey reports a unique-constraint violation (MySQL error 1062).
func IsDuplicateKey(err error) bool {
	var me *mysql.MySQLError
	return errors.As(err, &me) && me.Number == 1062
}
