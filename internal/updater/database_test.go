package updater

import (
	"os"
	"testing"
)

func TestDatabaseReadsTheServerMajorAndSize(t *testing.T) {
	url := os.Getenv("DHOW_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("DHOW_TEST_DATABASE_URL is not set")
	}
	info, err := CommandTools{DatabaseURL: url}.Database(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if info.Major != RequiredPostgresMajor || info.Bytes <= 0 {
		t.Fatalf("got %+v", info)
	}
}

func TestDatabaseFailsClosedWhenTheServerIsNotThere(t *testing.T) {
	if _, err := (CommandTools{DatabaseURL: "postgres://nobody@127.0.0.1:1/none?sslmode=disable&connect_timeout=1"}).Database(t.Context()); err == nil {
		t.Fatal("an unreachable database did not fail the check")
	}
}
