package e2e_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	config "github.com/Khaymah/dhow/apps/server/internal/Config"
)

const rollbackActorOf = `(SELECT "TriggeredByUserId" FROM "PipelineRuns" WHERE "Trigger" = 'rollback' AND "TriggeredByUserId" IS NOT NULL LIMIT 1)`

func TestARollbackRetryIsSkippedWhenTheUserWhoAskedCanNoLongerRollBack(t *testing.T) {
	cases := []struct {
		name   string
		change string
	}{
		{"membership removed", `UPDATE "Memberships" SET "IsDeleted" = true WHERE "UserId" = ` + rollbackActorOf},
		{"role lowered to viewer", `UPDATE "Memberships" SET "Role" = 'viewer' WHERE "UserId" = ` + rollbackActorOf},
		{"user disabled", `UPDATE "Users" SET "Disabled" = true WHERE "Id" = ` + rollbackActorOf},
		{"user deleted", `UPDATE "Users" SET "IsDeleted" = true WHERE "Id" = ` + rollbackActorOf},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := newDeployWorld(t).shipped(t)
			first := s.failedManualRollback(t)
			s.sql(t, tc.change)
			s.ageReleases(t, config.RollbackRetryAfter+time.Second)

			assert.Zero(t, secondOf(s.recoverOnce(t)), "no retry starts for a user who lost the right")
			assert.Equal(t, 1, s.rollbackRuns(t))
			assert.Zero(t, s.automaticRuns(t, "rollback"))
			_, state, _ := first.rows(t)
			assert.Equal(t, "rollback_failed", state, "the group is left for a person")

			s.ageReleases(t, config.RollbackRetryAfter+time.Second)
			assert.Zero(t, secondOf(s.recoverOnce(t)), "the skip is not tried again")
		})
	}
}
