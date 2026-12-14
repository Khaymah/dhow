package migrations_test

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	dbtest "github.com/Khaymah/dhow/apps/server/internal/Database/Testing"
)

var (
	reQueryName   = regexp.MustCompile(`(?m)^-- name: (\w+)`)
	reUpdateTable = regexp.MustCompile(`(?is)\bUPDATE\s+(?:ONLY\s+)?(?:"\w+"\s*\.\s*)?"(\w+)"`)
	reWhere       = regexp.MustCompile(`(?is)\bWHERE\b(.*?)(?:\bRETURNING\b|$)`)
	reScoped      = regexp.MustCompile(`"OrganizationId"\s*=\s*(?:@\w+|sqlc\.n?arg\(\s*'?\w+'?\s*\))`)
)

var scopedModules = []string{"Jobs", "Pipelines", "Notifications"}

var systemWideUpdates = map[string]string{
	"FailTimedOutQueuedJobs":            "the reconciler sweeps the queue of every organization in one batch",
	"ClaimPendingRun":                   "the run worker claims the next pending run of any organization",
	"ResolveRunnerOutages":              "the outage sweep closes the outages of every organization",
	"TrimNotificationInbox":             "the inbox belongs to one user across organizations, and UserId is its scope",
	"PurgeNotificationInbox":            "the retention worker purges the inbox of every organization by age",
	"MarkAllNotificationInboxRead":      "the inbox belongs to one user across organizations, and UserId is its scope",
	"MarkNotificationInboxReadIfUnread": "the inbox belongs to one user across organizations, and UserId is its scope",
	"MarkNotificationInboxRead":         "the inbox belongs to one user across organizations, and UserId is its scope",
	"FailStaleLogExports":               "the export retention sweeps the stale exports of every organization in one batch",
	"ExpireLogExports":                  "the export retention sweeps the expired exports of every organization in one batch",
	"ReplaceNotificationConfigs":        "the key rotation rewrites the sealed configs of every organization and matches the exact old ciphertext",
}

func organizationTables(t *testing.T) map[string]bool {
	t.Helper()
	pool := dbtest.NewPool(t)
	rows, err := pool.Query(context.Background(), `SELECT table_name FROM information_schema.columns
		WHERE table_schema = current_schema() AND column_name = 'OrganizationId'`)
	require.NoError(t, err)
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var name string
		require.NoError(t, rows.Scan(&name))
		out[name] = true
	}
	require.NoError(t, rows.Err())
	return out
}

func queryModules(t *testing.T) []string {
	t.Helper()
	dirs := make([]string, 0, len(scopedModules))
	for _, module := range scopedModules {
		dirs = append(dirs, filepath.Join("..", "..", "Modules", module, "Queries"))
	}
	return dirs
}

func unscopedUpdates(t *testing.T, tables map[string]bool) []string {
	t.Helper()
	var found []string
	for _, dir := range queryModules(t) {
		files, err := filepath.Glob(filepath.Join(dir, "*.sql"))
		require.NoError(t, err)
		require.NotEmpty(t, files, dir)
		for _, file := range files {
			body, err := os.ReadFile(file)
			require.NoError(t, err)
			found = append(found, scanFile(string(body), tables, filepath.Base(filepath.Dir(filepath.Dir(file)))+"/"+filepath.Base(file))...)
		}
	}
	sort.Strings(found)
	return found
}

func unscopedTables(stmt string, tables map[string]bool) []string {
	var out []string
	locs := reUpdateTable.FindAllStringSubmatchIndex(stmt, -1)
	for i, loc := range locs {
		end := len(stmt)
		if i+1 < len(locs) {
			end = locs[i+1][0]
		}
		if !tables[stmt[loc[2]:loc[3]]] {
			continue
		}
		where := reWhere.FindStringSubmatch(stmt[loc[1]:end])
		if where == nil || !reScoped.MatchString(where[1]) {
			out = append(out, stmt[loc[2]:loc[3]])
		}
	}
	return out
}

func scanFile(body string, tables map[string]bool, file string) []string {
	var out []string
	locs := reQueryName.FindAllStringSubmatchIndex(body, -1)
	for i, loc := range locs {
		end := len(body)
		if i+1 < len(locs) {
			end = locs[i+1][0]
		}
		if len(unscopedTables(body[loc[1]:end], tables)) > 0 {
			out = append(out, body[loc[2]:loc[3]]+" ("+file+")")
		}
	}
	return out
}

func TestTheScopeCheckerCatchesEveryBypass(t *testing.T) {
	tables := map[string]bool{"Jobs": true, "Leases": true}
	for _, c := range []struct {
		name string
		sql  string
		want []string
	}{
		{"scoped by a named parameter", `UPDATE "Jobs" SET "State" = 'x' WHERE "OrganizationId" = @organization_id AND "Id" = @id`, nil},
		{"scoped by sqlc.arg", `UPDATE "Jobs" SET "State" = 'x' WHERE "Id" = @id AND "OrganizationId" = sqlc.arg(org)`, nil},
		{"scoped through an alias", `UPDATE "Jobs" j SET "State" = 'x' WHERE j."OrganizationId" = @organization_id`, nil},
		{"by id only", `UPDATE "Jobs" SET "State" = 'x' WHERE "Id" = @id`, []string{"Jobs"}},
		{"no where at all", `UPDATE "Jobs" SET "State" = 'x'`, []string{"Jobs"}},
		{"the column only in returning", `UPDATE "Jobs" SET "State" = 'x' WHERE "Id" = @id RETURNING "OrganizationId" = @organization_id, *`, []string{"Jobs"}},
		{"the column only in the set list", `UPDATE "Jobs" SET "OrganizationId" = @organization_id WHERE "Id" = @id`, []string{"Jobs"}},
		{"compared to a column, not a parameter", `UPDATE "Jobs" SET "State" = 'x' WHERE "OrganizationId" = "Id"`, []string{"Jobs"}},
		{"a schema qualified table", `UPDATE "public"."Jobs" SET "State" = 'x' WHERE "Id" = @id`, []string{"Jobs"}},
		{"a schema qualified table, scoped", `UPDATE "public"."Jobs" SET "State" = 'x' WHERE "OrganizationId" = @organization_id`, nil},
		{"a second update in a CTE", `WITH a AS (UPDATE "Jobs" SET "State" = 'x' WHERE "OrganizationId" = @organization_id RETURNING 1)
			UPDATE "Leases" SET "State" = 'y' WHERE "Id" = @id`, []string{"Leases"}},
		{"both updates of a CTE unscoped", `WITH a AS (UPDATE "Jobs" SET "State" = 'x' WHERE "Id" = @id RETURNING 1) UPDATE "Leases" SET "State" = 'y' WHERE "Id" = @id`, []string{"Jobs", "Leases"}},
		{"an upsert is not an update of a table", `INSERT INTO "Jobs" ("Id") VALUES (@id) ON CONFLICT ("Id") DO UPDATE SET "State" = 'x'`, nil},
		{"a table without the column", `UPDATE "Elsewhere" SET "State" = 'x' WHERE "Id" = @id`, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			assert.Equal(t, c.want, unscopedTables(c.sql, tables))
		})
	}
}

func TestEveryUpdateOfAnOrganizationTableFiltersByTheOrganization(t *testing.T) {
	tables := organizationTables(t)
	require.True(t, tables["Jobs"] && tables["PipelineRuns"] && tables["NotificationChannels"])
	var offenders []string
	for _, entry := range unscopedUpdates(t, tables) {
		name, _, _ := strings.Cut(entry, " ")
		if _, ok := systemWideUpdates[name]; !ok {
			offenders = append(offenders, entry)
		}
	}
	assert.Empty(t, offenders, "an UPDATE of a table with OrganizationId must filter by it, or be listed in systemWideUpdates with a reason")
}

func TestTheSystemWideUpdateAllowListHasNoStaleOrUnexplainedEntries(t *testing.T) {
	tables := organizationTables(t)
	seen := map[string]bool{}
	for _, entry := range unscopedUpdates(t, tables) {
		name, _, _ := strings.Cut(entry, " ")
		seen[name] = true
	}
	for name, reason := range systemWideUpdates {
		assert.NotEmpty(t, strings.TrimSpace(reason), name)
		assert.True(t, seen[name], "%s is allow-listed but does not need it", name)
	}
}
