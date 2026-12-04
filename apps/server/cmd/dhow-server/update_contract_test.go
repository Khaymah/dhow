package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	installer "github.com/Khaymah/dhow/apps/server/internal/Core/Installer"
	updates "github.com/Khaymah/dhow/apps/server/internal/Modules/Updates"
	"github.com/Khaymah/dhow/internal/updater"
)

const contractRequestID = "0198f0a2-0000-7000-8000-000000000001"

func TestTheServerRequestFileIsWhatTheHelperAccepts(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	require.NoError(t, updates.FileHelper{Dir: dir}.Submit(updates.NewRequest(contractRequestID, "1.4.2", now)))
	data, err := os.ReadFile(filepath.Join(dir, "request.json"))
	require.NoError(t, err)
	req, err := updater.ParseRequest(data)
	require.NoError(t, err)
	assert.Equal(t, updater.Request{Schema: updater.RequestSchema, RequestId: contractRequestID, Version: "1.4.2", Reason: updater.ReasonUser, NotAfter: now.Add(updates.RequestLifetime)}, req)
}

func TestEveryStatusTheHelperWritesIsWhatTheServerReads(t *testing.T) {
	started := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	for _, result := range []string{updater.ResultRunning, updater.ResultOK, updater.ResultFailed, updater.ResultRolledBack, updater.ResultNeedsAttention} {
		for _, step := range []string{updater.StepPrepared, updater.StepSwap, updater.StepCommitted, updater.StepRollback, updater.StepAttention, updater.StepDone} {
			st := updater.Status{
				Schema: updater.StatusSchema, RequestId: contractRequestID, Step: step, Result: result, Code: "HEALTH_CHECK_FAILED",
				From: "1.4.1", To: "1.4.2", DatabaseRestored: result == updater.ResultRolledBack,
				Commands: []string{"sudo dhow-server update rollback"}, StartedAt: started, FinishedAt: started.Add(time.Minute),
			}
			data, err := json.Marshal(st)
			require.NoError(t, err)
			dir := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(dir, "status.json"), data, 0o644))
			got, found, err := updates.FileHelper{Dir: dir, TrustedUID: uint32(os.Getuid())}.Status()
			require.NoError(t, err, string(data))
			assert.True(t, found)
			assert.Equal(t, st.Result, got.Result)
			assert.Equal(t, st.Step, got.Step)
			assert.Equal(t, st.RequestId, got.RequestId)
			assert.Equal(t, st.Commands, got.Commands)
		}
	}
}

func TestTheHostFactsTheHelperWritesAreWhatTheServerReads(t *testing.T) {
	assert.Equal(t, installer.HostFactsFile, updater.HostFileName)
	dir := t.TempDir()
	facts := installer.CollectHostFacts(context.Background(), installer.NewHost(), time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC))
	data, err := json.Marshal(facts)
	require.NoError(t, err)
	store := updater.DiskStore{RequestDir: dir, OwnUID: uint32(os.Getuid())}
	require.NoError(t, store.WriteHost(data))
	got, state, err := updates.FileHelper{Dir: dir, TrustedUID: uint32(os.Getuid())}.Host()
	require.NoError(t, err)
	assert.Equal(t, updates.HostReported, state)
	assert.Equal(t, facts, got)
}
