// Command auditverify walks the local audit chain (local-profile step 8) and
// reports the first broken link. Exit 0: intact; 1: broken; 2: could not check.
// `make audit-verify` runs it against the Compose Postgres.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/tmorais/software-factory/internal/audit/pgaudit"
)

func main() {
	dsn := flag.String("pg-dsn", envOr("FACTORY_PG_DSN", "postgres://factory:factory@localhost:5432/factory?sslmode=disable"), "Postgres DSN holding audit_events")
	flag.Parse()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	sink, err := pgaudit.Open(ctx, *dsn)
	if err != nil {
		fmt.Fprintln(os.Stderr, "audit-verify:", err)
		os.Exit(2)
	}
	defer sink.Close()
	rep, err := sink.Verify(ctx)
	if err != nil {
		fmt.Fprintln(os.Stderr, "audit-verify:", err)
		sink.Close()
		os.Exit(2)
	}
	if rep.Broken != nil {
		fmt.Printf("audit chain BROKEN at seq %d: %s (last good seq %d, hash %s)\n", rep.Broken.Seq, rep.Broken.Reason, rep.HeadSeq, rep.HeadHash)
		sink.Close()
		os.Exit(1)
	}
	fmt.Printf("audit chain OK: %d events, head seq %d hash %s\n", rep.Rows, rep.HeadSeq, rep.HeadHash)
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
