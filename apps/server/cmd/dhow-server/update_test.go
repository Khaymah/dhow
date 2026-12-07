package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	app "github.com/Khaymah/dhow/apps/server/internal/App"
	"github.com/Khaymah/dhow/internal/updater"
)

func TestRunUpdateRejectsBadArguments(t *testing.T) {
	for _, args := range [][]string{{"update"}, {"update", "downgrade"}, {"update", "apply", "1.2.0"}} {
		require.ErrorIs(t, run(context.Background(), args), app.ErrUpdateUsage, args)
	}
}

func TestRunUpdateChangesNothingWithoutRoot(t *testing.T) {
	if os.Geteuid() == updater.RootUID {
		t.Skip("running as root")
	}
	for _, command := range []string{"apply", "rollback", "recover"} {
		require.ErrorIs(t, run(context.Background(), []string{"update", command}), errUpdateNeedsRoot, command)
	}
}

func TestPrintUpdateStatus(t *testing.T) {
	dir := t.TempDir()
	uid := uint32(os.Geteuid())
	store := updater.DiskStore{
		RequestDir: filepath.Join(dir, "request"), StateDir: filepath.Join(dir, "state"), OwnUID: uid, RequestUID: uid, TrustFrom: dir,
	}
	require.NoError(t, os.Mkdir(store.RequestDir, 0o700))
	require.NoError(t, os.Mkdir(store.StateDir, 0o700))
	var out bytes.Buffer
	require.NoError(t, printUpdateStatus(&out, store))
	var empty map[string]any
	require.NoError(t, json.Unmarshal(out.Bytes(), &empty))
	assert.Nil(t, empty["Status"])
	assert.Nil(t, empty["OpenJournal"])

	require.NoError(t, store.WriteStatus(updater.Status{Schema: updater.StatusSchema, Result: updater.ResultOK, To: "1.1.0"}))
	require.NoError(t, store.WriteJournal(updater.Journal{Schema: updater.JournalSchema, Step: updater.StepSwap}))
	out.Reset()
	require.NoError(t, printUpdateStatus(&out, store))
	assert.Contains(t, out.String(), `"Result": "ok"`)
	assert.Contains(t, out.String(), `"Step": "swap"`)
}
