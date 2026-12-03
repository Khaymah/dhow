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
	reUpdateTable = regexp.MustCompile(`(?is)\bUPDATE\s+(?:ONLY\s+)?"(\w+)"(.*)$`)
	reWhere       = regexp.MustCompile(`(?is)\bWHERE\b(.*)$`)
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

func unscopedUpdates(t *testing.T, tables map[string]bool) []string {
	t.Helper()
	var found []string
	for _, module := range scopedModules {
		files, err := filepath.Glob(filepath.Join("..", "..", "Modules", module, "Queries", "*.sql"))
		require.NoError(t, err)
		require.NotEmpty(t, files, module)
		for _, file := range files {
			body, err := os.ReadFile(file)
			require.NoError(t, err)
			found = append(found, scanFile(string(body), tables, filepath.Base(file))...)
		}
	}
	sort.Strings(found)
	return found
}

func scanFile(body string, tables map[string]bool, file string) []string {
	var out []string
	locs := reQueryName.FindAllStringSubmatchIndex(body, -1)
	for i, loc := range locs {
		end := len(body)
		if i+1 < len(locs) {
			end = locs[i+1][0]
		}
		name, stmt := body[loc[2]:loc[3]], body[loc[1]:end]
		m := reUpdateTable.FindStringSubmatch(stmt)
		if m == nil || !tables[m[1]] {
			continue
		}
		where := reWhere.FindStringSubmatch(m[2])
		if where == nil || !strings.Contains(where[1], `"OrganizationId"`) {
			out = append(out, name+" ("+file+")")
		}
	}
	return out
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
