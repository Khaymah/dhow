package unit_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	auth "github.com/Khaymah/dhow/apps/server/internal/Core/Auth"
	apperrors "github.com/Khaymah/dhow/apps/server/internal/Core/Errors"
	i18n "github.com/Khaymah/dhow/apps/server/internal/Core/I18n"
	installer "github.com/Khaymah/dhow/apps/server/internal/Core/Installer"
	policy "github.com/Khaymah/dhow/apps/server/internal/Core/Policy"
	system "github.com/Khaymah/dhow/apps/server/internal/Modules/System"
	gen "github.com/Khaymah/dhow/apps/server/internal/Modules/System/Gen"
	support "github.com/Khaymah/dhow/apps/server/internal/Modules/System/Test/Support"
	"github.com/Khaymah/dhow/internal/installer/fakesys"
)

const liveStreamCode = "liveStream"

type streamFixture struct {
	controller *system.Controller
	now        time.Time
}

func newStreamFixture() *streamFixture {
	f := &streamFixture{now: doctorNow}
	clock := func() time.Time { return f.now }
	watch := system.NewStreamWatch(clock)
	health := system.NewHealthService(support.FakeDB{}, support.FakeMigrations{}, support.DiscardLogger())
	f.controller = system.NewController(health, system.NewMetaService(support.FakeQueries{})).
		WithStreamWatch(watch).
		WithDoctor(system.NewDoctorService(health, doctorBuild, system.DoctorOptions{
			Host: fakesys.New(), StateDir: privateStateDir, Clock: fixedClock{at: doctorNow}, Now: clock, Stream: watch,
		}))
	return f
}

func (f *streamFixture) report(user uuid.UUID, verdict gen.LiveStreamReportRequestVerdict) error {
	ctx := auth.WithPrincipal(context.Background(), auth.Principal{Subject: policy.Subject{UserID: user}})
	res, err := f.controller.ReportLiveStream(ctx, gen.ReportLiveStreamRequestObject{Body: &gen.LiveStreamReportRequest{Verdict: verdict}})
	if err != nil {
		return err
	}
	_, ok := res.(gen.ReportLiveStream200JSONResponse)
	if !ok {
		return apperrors.BadRequest()
	}
	return nil
}

func (f *streamFixture) check(t *testing.T, lang i18n.Locale) (gen.DoctorCheck, bool) {
	t.Helper()
	f.now = f.now.Add(system.DoctorCacheTTL + time.Second)
	data := doctorData(t, asUser(lang, ownerSubject()), f.controller)
	require.NotNil(t, data.Checks)
	for _, c := range *data.Checks {
		if c.Code == liveStreamCode {
			return c, true
		}
	}
	return gen.DoctorCheck{}, false
}

func TestAnInstanceNobodyReportedFromShowsNoLiveStreamCheck(t *testing.T) {
	f := newStreamFixture()
	_, found := f.check(t, i18n.En)
	assert.False(t, found, "an idle instance must not get a verdict nobody measured")
}

func TestADelayedReportIsAWarnThatNamesTheProxySettingAndLinksTheDocs(t *testing.T) {
	for lang, m := range map[i18n.Locale]installer.Messages{i18n.En: installer.NewMessages(installer.LangEn), i18n.Ar: installer.NewMessages(installer.LangAr)} {
		t.Run(string(lang), func(t *testing.T) {
			f := newStreamFixture()
			require.NoError(t, f.report(uuid.New(), gen.Delayed))
			check, found := f.check(t, lang)
			require.True(t, found)
			assert.Equal(t, gen.DoctorStatusWarn, check.Status, "a buffering proxy is a warning, never a failure")
			require.NotNil(t, check.Fix)
			assert.Equal(t, m.T(installer.KeyAdviceLiveStream), *check.Fix)
			assert.Contains(t, *check.Fix, "proxy_buffering off")
			assert.Contains(t, *check.Fix, "flush_interval -1")
			require.NotNil(t, check.DocsPath)
			assert.Equal(t, i18n.DoctorDocsPath(lang, liveStreamCode), *check.DocsPath)
			assert.Contains(t, *check.DocsPath, "install/reverse-proxy.md#")
		})
	}
}

func TestAReachedReportAfterADelayedOneClearsTheWarning(t *testing.T) {
	f := newStreamFixture()
	require.NoError(t, f.report(uuid.New(), gen.Delayed))
	require.NoError(t, f.report(uuid.New(), gen.Reached))
	check, found := f.check(t, i18n.En)
	require.True(t, found)
	assert.Equal(t, gen.DoctorStatusOk, check.Status)
	assert.Nil(t, check.Fix)
	assert.Nil(t, check.DocsPath)
}

func TestADelayedReportOlderThanADayIsForgotten(t *testing.T) {
	f := newStreamFixture()
	require.NoError(t, f.report(uuid.New(), gen.Delayed))
	f.now = f.now.Add(installer.StreamReportFresh)
	_, found := f.check(t, i18n.En)
	assert.False(t, found)
}

func TestAUserCannotFloodTheReportsButAnotherUserStillCan(t *testing.T) {
	f := newStreamFixture()
	noisy := uuid.New()
	for range 4 {
		require.NoError(t, f.report(noisy, gen.Reached))
	}
	for range 20 {
		require.NoError(t, f.report(noisy, gen.Delayed), "a report over the limit is dropped, not refused, so a reloading page logs no error")
	}
	check, found := f.check(t, i18n.En)
	require.True(t, found)
	assert.Equal(t, gen.DoctorStatusOk, check.Status, "the dropped reports did not change the verdict")
	require.NoError(t, f.report(uuid.New(), gen.Delayed))
	check, found = f.check(t, i18n.En)
	require.True(t, found)
	assert.Equal(t, gen.DoctorStatusWarn, check.Status, "another user is still heard")
}

func TestAReportWithoutASignedInUserIsRefused(t *testing.T) {
	f := newStreamFixture()
	_, err := f.controller.ReportLiveStream(context.Background(), gen.ReportLiveStreamRequestObject{Body: &gen.LiveStreamReportRequest{Verdict: gen.Delayed}})
	var app *apperrors.AppError
	require.ErrorAs(t, err, &app)
	assert.Equal(t, apperrors.Unauthenticated().Code, app.Code)
}

func TestAReportWithoutAStreamWatchAnswersUnavailableInsteadOfPanicking(t *testing.T) {
	health := system.NewHealthService(support.FakeDB{}, support.FakeMigrations{}, support.DiscardLogger())
	controller := system.NewController(health, system.NewMetaService(support.FakeQueries{}))
	ctx := auth.WithPrincipal(context.Background(), auth.Principal{Subject: policy.Subject{UserID: uuid.New()}})
	_, err := controller.ReportLiveStream(ctx, gen.ReportLiveStreamRequestObject{Body: &gen.LiveStreamReportRequest{Verdict: gen.Delayed}})
	var ae *apperrors.AppError
	require.ErrorAs(t, err, &ae)
	assert.Equal(t, apperrors.CodeServiceUnavailable, ae.Code)
}
