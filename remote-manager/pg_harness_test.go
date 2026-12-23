package main

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
)

// The whole test suite also runs on PostgreSQL:
//
//	WRM_TEST_DB_URL='postgres://postgres@localhost/postgres?host=/tmp/pg' go test .
//
// The address is of an account that may create databases. Every DB_PATH a test uses then stands
// for a database of its own, which is dropped at the end.

var testPG = struct {
	sync.Mutex
	base   string
	admin  *sql.DB
	byPath map[string]string
}{base: os.Getenv("WRM_TEST_DB_URL"), byPath: map[string]string{}}

func init() {
	if testPG.base == "" {
		return
	}
	fromEnv := databaseURL
	databaseURL = func() string {
		if v := fromEnv(); v != "" {
			return v
		}
		return testPGDatabase(resolveDBPath())
	}
}

func testPGDatabase(path string) string {
	testPG.Lock()
	defer testPG.Unlock()
	if u := testPG.byPath[path]; u != "" {
		return u
	}
	if testPG.admin == nil {
		d, err := openPostgres(context.Background(), testPG.base, false)
		if err != nil {
			panic(err)
		}
		testPG.admin = d
	}
	name := fmt.Sprintf("wrm_test_%d_%d", os.Getpid(), len(testPG.byPath)+1)
	if err := pgExecOutside(testPG.admin, `CREATE DATABASE `+name); err != nil {
		panic(err)
	}
	u, err := url.Parse(testPG.base)
	if err != nil {
		panic(err)
	}
	u.Path = "/" + name
	testPG.byPath[path] = u.String()
	return u.String()
}

// pgExecOutside runs a statement that cannot be part of a transaction, such as CREATE DATABASE.
func pgExecOutside(d *sql.DB, q string) error {
	c, err := d.Conn(context.Background())
	if err != nil {
		return err
	}
	defer c.Close()
	return c.Raw(func(x any) error {
		p, err := x.(*pgSession).d.acquire(context.Background())
		if err != nil {
			return err
		}
		defer p.release()
		return p.simple(context.Background(), q)
	})
}

// dropTestDatabases runs at the end of TestMain.
func dropTestDatabases() {
	testPG.Lock()
	defer testPG.Unlock()
	if testPG.admin == nil {
		return
	}
	for _, raw := range testPG.byPath {
		if u, err := url.Parse(raw); err == nil {
			if err := pgExecOutside(testPG.admin, `DROP DATABASE IF EXISTS `+strings.Trim(u.Path, "/")+` WITH (FORCE)`); err != nil {
				fmt.Fprintln(os.Stderr, err)
			}
		}
	}
	testPG.admin.Close()
}

// sqliteOnly skips a test that is about the SQLite file itself.
func sqliteOnly(t *testing.T) {
	t.Helper()
	if testPG.base != "" {
		t.Skip("this test is about the SQLite file")
	}
}
