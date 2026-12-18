package xjb_orm_postgres

import "testing"

func TestXJBORMPostgresPoolConcurrency(t *testing.T) {
	cfg := postgresTestConfig()
	cfg.ConnMaxIdle = 32
	if err := cfg.validate(); err != nil {
		t.Fatal(err)
	}
	maxOpen, maxIdle, _ := cfg.poolParams()
	if maxOpen != 0 || maxIdle != 32 {
		t.Fatalf("pool = %d/%d; want no total connection limit and 32 idle", maxOpen, maxIdle)
	}
	cfg.ConnMaxOpen, cfg.ConnMaxIdle = 1, 0
	if err := cfg.validate(); err != nil {
		t.Fatal(err)
	}
	maxOpen, maxIdle, _ = cfg.poolParams()
	if maxOpen != 1 || maxIdle != 1 {
		t.Fatalf("pool = %d/%d; want caller limit 1/1", maxOpen, maxIdle)
	}
}
