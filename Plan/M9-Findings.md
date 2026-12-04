# نتائج المراجعات الأمنية في M9

**بدأ:** 2026-12-03 · **القاعدة ([ADR-0120](ADR/0120-internal-security-review-only.md)):** Critical وHigh يتصلّحوا دايمًا ومعاهم اختبار regression. Medium يتصلّح أو يتقبل بـ ADR بموافقة Sabry. Low في الـ backlog. وخطورة المراجع مابتتنزّلش إلا بـ ADR.

المراجعات كلها داخلية ومستقلة (مراجع بسياق نضيف ما كتبش الكود)، ومفيش تدقيق خارجي. الخطة في [`M9-Hardening.md`](M9-Hardening.md).

## الجدول

| الرقم | المنطقة | الخطورة | الحالة | الـ PR | الاختبار |
|---|---|---|---|---|---|
| M7R-1 | الإشعارات: البريد | Low | اتقفل | #173 | `TestAMemberRemovedBeforeTheWorkerRunsGetsNoChannelEmailAndTheRowIsNotRetried` في `apps/server/internal/Modules/Notifications/Test/E2E/Routing_test.go` |
| M7R-2 | الإشعارات: الـ inbox | Low | مش ثغرة دلوقتي، ملاحظة تصميم | — | — |
| M7R-3 | تنزيل السجل | Low | خطر مقبول موثّق | — | — |
| M112-1 | بروتوكول الـ runner: النزول لنسخة أقدم | Low (Medium لما يبقى فيه بروتوكول 2) | اتقفل | #173 | `TestForgedSelectedIsNeverFollowedBlindly` في `apps/runner/internal/Client/Downgrade_test.go` |
| M112-2 | بروتوكول الـ runner: النزول مابيترجعش | Low | اتقفل | #173 | `TestStepDownIsLoggedAndExpires` في نفس الملف |
| M112-3 | بروتوكول الـ runner: اختبارات ناقصة | Low | اتقفل | #173 | `TestProtocolHeaderShapes` و`TestProtocolIsCheckedBeforeCredentials` في السيرفر، و`TestBlobPathNegotiates` في الـ runner |
| M112-4 | بروتوكول الـ runner: الأرقام المقبولة ظاهرة قبل الدخول | Info | مقبول ومكتوب في ADR-0126 | — | — |
| M94-1 | دخول الـ runners: الحد لكل عنوان بيرفض runners سليمة لما تبدأ مع بعض | Low | اتقفل (ADR-0132) | #174 | `TestManyValidRunnersFromOneAddressStartTogether` في `apps/server/internal/Modules/Runners/Test/Integration/AuthThrottle_test.go` |
| M94-2 | حد `Lease` لكل runner أشد من المكتوب في ADR-0042 | Info | مفتوح، يتراجع في M9.8 | — | — |
| M94-3 | الـ outbox: قاطع الدايرة بيحوّل الباقي لـ `dead` | Info | سلوك مقصود، يتوثّق | — | — |
| M95-1 | النشر بـ Compose: فحص الملف بعد الحل ناقص مفاتيح | Medium | اتقفل | #173 | `TestWhateverTheParserMissedFailsClosedAfterInterpolation` و`TestRealComposeOutputOfAcceptedFilesPassesAndOfDangerousFilesDoesNot` في `apps/plugins/deploy-compose/internal/resolved/resolved_test.go` |
| M95-2 | إعدادات البريد: الـ host بيقبل NUL وحروف تحكم | Low | اتقفل | #173 | `TestTheSMTPHostRefusesControlCharacters` في `apps/server/internal/Config/Settings/Mail_test.go` |
| M95-3 | الـ runner: عنوان سيرفر فيه port من غير host بيتقبل | Low | اتقفل | #173 | `TestAServerAddressWithoutAHostIsRefused` في `apps/runner/internal/Config/ServerUrl_test.go` |
| M95-4 | الـ runner: `RenderEnv` بيكتب القيمة من غير علامات التنصيص | Low | اتقفل | #173 | `TestRenderEnvQuotesWhatTheBareFormWouldChange` و`FuzzRenderEnvRoundTrip` في `internal/installer`، و`TestParseEnvFileReadsWhatTheInstallerWrites` في `apps/runner/internal/Config/Owner_test.go` |
| M95-5 | الـ installer المشترك: `DecodeAnswers` بيقبل قيمة فيها tab أو سطر جديد (من `!!binary`)، والـ encoder بيكتبها بشكل الـ decoder نفسه بيرفضه | Low | اتقفل: أي حرف تحكم (وU+2028 وU+2029) في أي قيمة أو مفتاح بيترفض وقت القراية | #174 | seed `769e17ef544e8c8d` في `internal/installer/testdata/fuzz/FuzzDecodeAnswers/` |
| M95-6 | installer السيرفر: بريد الـ proxy بيقبل `"` و`{` و`;` و`$`، والقيمة بتتكتب في ملف Caddy وnginx وفي argv بتاع certbot (ملف إجابات المشغّل أو سؤال التنصيب بس، وهم root أصلًا) | Medium | اتقفل: البريد ASCII صارم (حروف وأرقام و`. _ % + -` قبل `@`، وlabels دومين بعدها)، ونفس القاعدة في السؤال التفاعلي | #174 | seed `930e6c1c0d5faa33` في `apps/server/internal/Core/Installer/testdata/fuzz/FuzzParseAnswers/` |
| M95-7 | البريد: مستلم زي `a@b(\\\x1c)` بيتقبل، و`net/mail` بيكتبه في `To` بشكل مابيتقراش، فالرسالة بتطلع تالفة (مفيش header injection: فحص CR/LF موجود) | Low | اتقفل: الـ builder بيقرا `To` اللي كتبه تاني، وبيرفض المستلم لو مارجعش نفس العنوان (`ErrRecipientNotRepresentable`) | #174 | seed `d86cbb27416da8d3` في `apps/server/internal/Core/Mail/testdata/fuzz/FuzzBuildMessage/` |
| M95-8 | installer الـ runner: `https://host//` بيتكتب `https://host/` وبيتقرا `https://host`، فالشكل المكتوب مش ثابت | Low | اتقفل: كل `/` في الآخر بيتشال، للـ `URL` وللـ `ServerOrigin` | #174 | seed `687e226df32f7336` في `apps/runner/internal/Installer/testdata/fuzz/FuzzParseAnswers/` |
| M91-1 | النسخ الاحتياطي: فشل بعد مسح القاعدة مابيتقالش عليه | Medium | اتقفل | #173 | `TestRestoreThatFailsAfterTheWipeSaysTheDatabaseIsEmpty` و`TestRestoreChecksTheDumpIsReadableBeforeItWipesAnything` في `apps/server/cmd/dhow-server/backup_hardening_test.go` |
| M91-2 | النسخ الاحتياطي: نسخة من غير جزء القاعدة أو الإعدادات بتتقبل | Medium | اتقفل | #173 | `TestABackupWithoutADatabasePartIsRefusedEverywhere` في نفس الملف |
| M91-3 | النسخ الاحتياطي: الاسترجاع بيكتب في مسار من الـ manifest | Medium | اتقفل (قايمة سماح بعد ما قايمة المنع طلعت ناقصة) | #173 | `TestAForgedConfigRootCannotAimTheRestoreAtASystemPath` و`TestInPlaceAcceptsOnlyTheConfigDirectoryAndTheRootsTheOperatorNames` و`TestInPlaceRefusesASymbolicLinkInAnAncestor` في نفس الملف |
| M91-4 | النسخ الاحتياطي: كتابة الإعدادات مابتتفحصش قبل مسح القاعدة، والفشل بعدها برسالة عامة | Low | اتقفل | #173 | `TestPlanningStopsOnWhatCannotBeWrittenBeforeTheDatabaseIsTouched` و`TestAConfigWriteThatFailsAfterTheDatabaseIsRestoredIsReportedWithThePaths` |
| M91-5 | النسخ الاحتياطي: خطأ `pg_restore` ممكن يشيل قيمة صف | Low | اتقفل | #173 | `TestToolErrorsNeverCarryRowData` |
| M91-6 | النسخ الاحتياطي: رمز الخروج 92 («مفيش حاجة اتغيّرت») بعد ما القاعدة اترجّعت | Low | اتقفل | #173 | `TestABaseSwappedForALinkAfterPlanningIsNotFollowed` و`TestAnAllowedRootSwappedForALinkWhileTheDatabaseRestoresIsNotFollowed` (بيتأكدوا من الرمز 95) |
| M91-7 | النسخ الاحتياطي: مجلد الشغل مابيتفحصش بعد ما يتعمل | Low (Medium لو المشغّل اختار مجلد حد تاني يكتب فيه) | اتقفل جزء (الفحص بعد الإنشاء)، والباقي في M9.8 | #173 | `TestAWorkDirectoryThatAppearsBetweenTheCheckAndItsUseIsCheckedAgain` و`TestARestoreWorkDirectoryMustBePrivate` |
| M91-8 | النسخ الاحتياطي: الملف المؤقت وقت الكتابة باسم متوقَّع من غير `O_EXCL` | Low | اتقفل | #173 | `TestRestoreNeverWritesOverExistingConfigFilesWithoutForceAndConfirmation` (مفيش ملف مؤقت بيفضل) |
| M91-9 | النسخ الاحتياطي: نافذة بين فحص مجلدات الوجهة والكتابة تحت `--in-place-root` | Low | اتقفل جزء (الفحص بيتعاد قبل الكتابة)، والمشي بـ `openat` في M9.8 | #173 | `TestAnAllowedRootSwappedForALinkWhileTheDatabaseRestoresIsNotFollowed` |
| M91-10 | النسخ الاحتياطي: `backup create` مابيفحصش مجلد `--out` بقاعدة مجلد الشغل | Low | اتقفل | #174 | `TestCreateRefusesAnOutputDirectoryOthersCanOpen` في `apps/server/cmd/dhow-server/backup_prune_test.go` |
| M97A-1 | الـ runners: إنشاء registration token من غير العامل الحالي، ومسموح بـ PAT | Medium | اتقفل (ADR-0129): جلسة متصفح والعامل الحالي بس، والـ PAT بيترفض بـ `SESSION_REQUIRED` | #174 | `TokenFactor_test.go` و`TokenBody_test.go` في `apps/server/internal/Modules/Runners/Test/E2E/` |
| M97A-2 | العضوية: منح دور admin (دعوة أو تغيير دور أو binding) من غير العامل الحالي، ومسموح بـ PAT | Medium | اتقفل (ADR-0129) مع المسارين الناقصين M98A-1 وM98A-2. مراجعة مستقلة تانية مالقتش مسار منح فاضل | #174 | `AdminGrant_test.go` و`AdminGrantFollowUp_test.go` في `apps/server/internal/Modules/Identity/Test/E2E/` |
| M97A-3 | الدخول: ترتيب الأقفال في `Session.Throttle.go` معكوس بين `reserve` و`settleSuccess` (deadlock محتمل، مش متجرّب) | Low | اتقفل: الصفوف بتتقفل بترتيب واحد (العنوان وبعده الحساب) | #174 | `Modules/Session/Test/Integration/Throttle_test.go` |
| M97A-4 | الدخول: `failLogin` بيكتب صف تدقيق لكل مؤسسة، فالتوقيت بيفرّق حساب في مؤسسات كتير | Low | اتقاس (6.3 ms لمؤسسة واحدة و60.8 ms لـ 30) وماتصلّحش: الإصلاح محتاج نقل كتابة التدقيق للـ outbox. خطر مقبول في الـ backlog (M98B-6) | — | — |
| M97A-5 | المؤسسات: مع `DHOW_ORG_CREATION=any-user` مفيش حد لعدد المؤسسات لكل مستخدم | Low | اتقفل: حد 20 مؤسسة يملكها المستخدم (`ORGANIZATION_LIMIT`، 409)، وصاحب النسخة مش محدود. الحد على الإنشاء بس (M98B-1) | #174 | `TestAUserCannotOwnMoreOrganizationsThanTheLimit` و`TestParallelCreationsCannotPassTheOrganizationLimit` |
| M97A-6 | MFA: مفتاح القفل مشترك بين الدخول والـ step-up، فاللي معاه كلمة السر يقدر يقفل TOTP مؤقتًا | Info | يتكتب جنب F14 في نموذج الأمان | — | — |
| M97B-1 | الصلاحيات: binding على مستوى المشروع بينزّل الدور، ومسارات المؤسسة (قايمة الـ jobs والموافقات والـ inbox) مابتشوفوش | Info | مش ممكن دلوقتي (مفيش طريقة تعمل binding بنطاق مشروع). يتكتب في ADR الميزة، زي M7R-2 | — | — |
| M97B-2 | الاستعلامات: `UPDATE` بالـ `"Id"` بس في Jobs وPipelines وNotifications، ومحمية بقفل بنطاق المؤسسة قبلها | Info | دفاع في العمق، في M9.8: إضافة `"OrganizationId"` واختبار بيمنع الرجوع | — | — |
| M97C-1 | دخول الـ runners: الحد بالعنوان بس وبيتحسب قبل التحقق، فـ job يقدر يقفل كل الـ runners اللي ورا نفس الـ NAT (الشكل العدائي لـ M94-1) | Medium | اتقفل (ADR-0132): الفشل بيتحسب بعد التحقق وبالـ runner، والإثبات الصحيح عمره ما بيترفض | #174 | `TestBrokenRequestsFromOneAddressDoNotLockRunnersThatProveTheirSecret` و`TestThePerAddressCeilingAnswersQuicklyAndNeverBlocksAValidProof` و`TestAValidProofSucceedsWhileItsRunnerIsLockedAndClearsTheCount` في `apps/server/internal/Modules/Runners/Test/Integration/AuthThrottle_test.go` |
| M97C-2 | الـ runner: `DHOW_RUNNER_RUNSC_PATH` بيعلن `gvisor` ومفيش كود بيستخدمه، فـ job بـ `Isolation: gvisor` بيشتغل في crun عادي | Medium | اتقفل (ADR-0130): `gvisor` مابيتعلنش، والمتغيّر بيوقف الإقلاع | #174 | `TestGVisorIsNeverAdvertised` في `apps/runner/internal/App/Isolation_test.go` |
| M97C-3 | الـ runner: الصور المسحوبة مابتتمسحش ومالهاش حد حجم، فالقرص ممكن يتملى | Medium | اتقفل (ADR-0130): حد حجم 20 GiB وعمر 7 أيام، والمسح قبل كل سحب | #174 | `TestPlanPruneRemovesByAgeThenBySize` في `Podman.Images_test.go`، وخمس اختبارات `TestRealPodman*` على Podman حقيقي في `Podman.Images_real_test.go` (بتشتغل في `make runner-isolation`) |
| M97C-4 | الاسترجاع: تسلسل `FencingTokens` بيرجع لورا بعد استرجاع نسخة قديمة، فالـ runners بترفض كل منحة | Low | اتقفل (ADR-0133): `backup restore` بيرفع التسلسل لوقت الساعة بالميكروثانية، ولو فشل بيقف برمز 101 | #174 | `backup_fencing_test.go` في `apps/server/cmd/dhow-server/`، وسيناريو الفوضى `TestLosingTheDatabaseAndRestoringABackupLosesTheJobsInFlightAndFencesTheOldLeases` (لسه ماتشغّلش في الـ CI) |
| M97C-5 | الـ runner: سحب صورة مثبّتة بالـ digest بيروح لأي host من غير فحص `netguard` | Low | اتقفل | #174 | `TestThePullChecksTheRegistryHostFirst` في `apps/runner/internal/Sandbox/Podman/Podman.Registry_test.go` |
| M97D-1 | الـ pipelines: شرط `if:` بيتقيّم بمتغيّرات بيئة محمية قبل فحص الـ ref المسموح | Low | اتقفل: الـ ref المرفوض بيتخطّى قبل ما أي expression يشوف متغيّرات البيئة | #174 | `Environments_test.go` في `apps/server/internal/Modules/Pipelines/Test/E2E/` |
| M97D-2 | البريد: اتصال SMTP بـ dialer عادي، والفحص على العنوان المكتوب بس (المدير بس) | Low | اتقفل: العنوان اللي اتحلّ بيتفحص وقت الاتصال | #174 | `apps/server/internal/Core/Mail/Smtp_test.go` |
| M97D-3 | تثبيت الصور: السيرفر بيكلّم أي registry عام بطلب من الـ pipeline، بمعدّل محدود | Info | مقبول، حد لعدد الـ hosts اختياري | — | — |
| M97F-1 | النشر بـ Compose: اسم المشروع الافتراضي هو اسم الهدف، وهدفين بنفس الاسم في بيئتين على نفس الجهاز بيدوسوا على بعض | Medium | اتقفل (ADR-0131): السيرفر بيرفض هدف تاني بنفس الاسم على نفس الجهاز (`COMPOSE_PROJECT_TAKEN`، 409)، والأهداف المكرّرة الموجودة بتاخد تحذير وقت الإقلاع وبتفضل شغّالة (قرار Sabry)، والإضافة بترفض النشر فوق مشروع هدف تاني (M98F-1) | #174 | `Modules/Environments/Test/E2E/ComposeProject_test.go`، و`owner_test.go` في `apps/plugins/deploy-compose/internal/``stack/` |
| M97F-2 | النشر بـ Compose: قاعدة `com.docker.` بتتعدّى بـ label في صيغة القايمة فيه `${...}` | Low | اتقفل: مفاتيح الـ labels اللي فيها interpolation مرفوضة، والفحص بيتعاد على الموديل بعد الحل | #174 | اختبارات `apps/plugins/deploy-compose/internal/``policy/` و`resolved/` |
| M97F-3 | النشر بـ Compose: mount من نوع `image` بيعدّي من غير تثبيت ولا قايمة صور | Low | اتقفل: صورة الـ mount بتتثبّت بالـ digest زي صورة الـ service | #174 | اختبارات `apps/plugins/deploy-compose/internal/``policy/` و`resolved/` |
| M97F-4 | النشر بـ Compose: `up` من غير `--remove-orphans`، فخدمة من إصدار فاشل بتفضل شغّالة بعد الرجوع | Low | اتقفل: `--remove-orphans` مع كل تشغيل ومع الرجوع (وفحص المالك قبله، M98F-4) | #174 | اختبارات `apps/plugins/deploy-compose/internal/``stack/`، وسيناريو الرجوع في e2e الإضافة |
| M97F-5 | `internal/archive`: `Unpack` و`Pack` مافيهمش فحص `dotsOnlyLead` اللي في `Walk` (مفيش مستدعي لـ `Unpack` بره الاختبارات) | Info | اتقفل: قاعدة واحدة لهدف الـ link في `Pack` و`Unpack` و`Walk` | #174 | `internal/archive/Links_test.go` |
| M97E-1 | الـ masking: base64 المقسوم على سطور (`base64` الافتراضي بيقسم على 76) مابيتغطّاش كله، وبادئة زي `user:` بتسيب كل السطور ظاهرة | Medium | اتقفل بعد تلات مراجعات عدائية: الفواصل (لحد 16 بايت نهايات سطور و256 مسافة) بتتعدّى جوه المطابقة عند أي shift وأي عرض | #174 | `TestIndentedWrappedBlocksAreMasked` و`FuzzMaskerWrappedBase64` في `apps/runner/internal/Masking/` |
| M97E-2 | الـ masking: سر أكبر من 4 KiB (والسيرفر بيقبل لحد 32 KiB) مابيتغطّاش وهو base64 أو hex | Low | اتقفل: الأسرار الطويلة بتتغطّى بـ hash لكل block بمفتاح عشوائي، والباقي أقل من 32 حرف عند كل طرف | #174 | `Long_test.go` في `apps/runner/internal/Masking/` |
| M97E-3 | Compose: `DHOW_SECRET_KEY` و`DHOW_DATABASE_URL` وكلمة سر SMTP في `environment:` بدل Docker secrets (المتغيّرات `_FILE` مدعومة) | Low | متأجّل في الـ backlog: التحويل محتاج تصميم لترقية التنصيبات الموجودة من الـ installer ومعاه ADR | — | — |
| M97E-4 | فحص التسريب: مابيمسحش ردود مسارات الأسرار والمفاتيح والتوكنز، ومافيهوش صيغة base64 المقسوم | Low | اتقفل: الـ demo بيمسح ردود المسارات دي، والفاحص بيلاقي base64 المقسوم على 76 | #174 | `TestAValueBase64EncodedAndWrappedAt76ColumnsIsFound` في `internal/leaksweep/`، و`deploy/m7-demo/scenario.sh` |
| M97E-5 | بواقي صغيرة: الـ sealer القديم لسه متبني، و`GitConnections.TokenSealed` من غير `Spec`، وأعمدة بتشارك نفس الـ label، و`ReadSecretFile` من غير فحص الرابط والمالك | Info | دفاع في العمق، في M9.8 | — | — |
| M97E-6 | قايمة الأسرار بترجّع `SizeBytes` بالظبط (طول السر) | Info | يتوثّق أو يتقرّب لفئات | — | — |
| M92-1 | `migrate dry-run --against-backup`: الاسترجاع والترحيل على النسخة المؤقتة كانوا بيتعملوا بالـ role الإداري، فنسخة مصنوعة تشغّل SQL بصلاحياته | Medium | اتقفل: الـ role الإداري بيعمل القاعدة المؤقتة ويمسحها بس، والباقي بالـ role العادي | #174 | `TestDryRunRestoresAndMigratesAsTheLiveRoleAndNeverAsTheAdmin` و`TestDryRunHidesTheTemporaryDatabaseFromOtherRoles` في `apps/server/cmd/dhow-server/backup_dryrun_role_test.go` |
| M92-2 | الـ dry-run: `?dbname=` في العنوان بيغيّر القاعدة اللي الاتصال بيوصلها | Low | اتقفل: `dbname` و`service` و`servicefile` مرفوضين، و`current_database()` بيتفحص مرتين | #174 | `TestADryRunAddressMayNotNameAnotherDatabaseThroughItsQuery` و`TestTheDryRunChecksWhichDatabaseAConnectionReached` في `apps/server/cmd/dhow-server/backup_dryrun_url_test.go` |
| M92-3 | الـ dry-run: القاعدة المؤقتة بتفضل بعد SIGHUP أو kill، والوثيقة بتقول «في كل الحالات» | Low | اتقفل: SIGHUP بيتعالج، وكل تشغيل بيمسح البواقي الأقدم من 24 ساعة (العمر من comment القاعدة) | #174 | `TestTheStopSignalsIncludeHangUp` و`TestADryRunDropsOnlyOldLeftoverDatabasesAndStampsItsOwn` في `apps/server/cmd/dhow-server/backup_dryrun_sweep_test.go` |
| M92-4 | الـ dry-run: بيفك `config.tar` (فيه `DHOW_SECRET_KEY`) في مجلد الشغل وهو مش محتاجه | Low | اتقفل: `database.pgdump` بس | #174 | `TestADryRunStagesOnlyTheDatabasePartAndLeavesNothingBehind` في `apps/server/cmd/dhow-server/backup_dryrun_stage_test.go` |
| M92-5 | النسخ: kill وقت الكتابة بيسيب `.dhowbak.partial`، ومع الوقت بيملى القرص | Low | اتقفل: الملفات النص مكتوبة بتتمسح مع مسح مجلدات التجهيز القديمة | #174 | `TestStaleStagingDirectoriesAreSweptAndNothingElse` في `apps/server/cmd/dhow-server/backup_hardening_test.go` |
| M92-6 | النسخ: حد الحجم تقدير قبل الكتابة بس | Low | اتقفل: الحجم الحقيقي بيتفحص بعد الكتابة، والملف الزايد بيتمسح برمز خروج 96 ومن غير مسح القديم | #174 | `TestCreateChecksTheRealSizeAfterWritingAndNeverPrunesThen` و`TestAnOversizedFileIsRemovedAndExitsWithTheLimitCode` في `apps/server/cmd/dhow-server/backup_size_test.go` |
| M92-7 | الوثائق: أمر Compose بيقول «بدّل `PASSWORD`» والكلمة مش في الأمر | Low | اتقفل في `docs/install/backup.md` بالنسختين | #174 | `make docs-check` |
| M92-8 | الوثائق: مالك مفتاح النسخ في Compose مش دايمًا root | Info | اتقفل في الوثيقة | #174 | — |
| M92-9 | وحدة الـ timer بتشتغل بـ root، والوثيقة كانت بتقول «نفس حماية خدمة داو» | Info | اتقفل في الوثيقة (root من غير capabilities، ومكتوب ليه) | #174 | — |
| M92-10 | المثبّت بيمسح `dhow-backup.{service,timer}` حتى لو المشغّل هو اللي كتبهم | Info | اتقفل: بيمسح اللي كتبه بس، وبيطبع سطر باللي سابه | #174 | `TestTurningTheTimerOffLeavesUnitsTheInstallerDidNotWrite` و`TestUninstallLeavesUnitsTheInstallerDidNotWrite` في `apps/server/internal/Core/Installer/Backup_units_test.go` |
| M92-11 | جملة الحل لـ `BACKUP_RESTORE_REFUSED` بتقول `--force` حتى لو الرفض بسبب وجهة الإعدادات | Info | اتقفل: الجملة بقت تسمّي الأسباب التلاتة | #174 | — |
| M92-12 | `uninstall --purge` بيمسح مفتاح النسخ والنسخ نفسها بتفضل، فمابتتفتحش | Info | اتقفل: التحذير بيسمّي المفتاح والنسخ اللي محتاجاه | #174 | `TestThePurgeWarningNamesTheBackupKeyAndTheBackupsThatNeedIt` في نفس الملف |
| M98C-1 | الـ throttle (الإصلاح الأول): عدّ الصفوف بـ prefix بيعمل sequential scan، فطلب فاشل بيكلّف وقت بحجم الجدول (251 ms على 300 ألف صف) | Medium | اتقفل قبل الدمج: العدّاد بقى بالـ runner لوحده، ومفيش عدّ ولا سقف صفوف | #174 | `TestAFreshFailureRunsAFixedNumberOfStatementsWhateverTheTableHolds` في `apps/server/internal/Modules/Runners/Test/Integration/AuthThrottle_test.go` |
| M98C-2 | الـ throttle مابيحدّش تكلفة إثبات غلط لـ runner معروف (قراءتين وتحقق Ed25519 لكل طلب بعد الـ 20) | Low | خطر مقبول ومقاس في ADR-0132: 800 لـ 1450 طلب في الثانية، ومفيش طلب صحيح فشل | — | — |
| M98C-3 | فرق توقيت بين runner معروف ومش معروف في أول فشل | Low | اتقفل: عدد الاستعلامات متساوي ومعاه تحقق وهمي | #174 | `TestTimingRunnerAuthenticateDoesNotRevealWhetherARunnerExists` في `make timing` |
| M98C-4 | 600 طلب بايظ بيقفلوا سقف العنوان، فـ runner سليم طلبه فشل قبل الإثبات بياخد `Retry-After` | Low | خطر مقبول في ADR-0132 (الإثبات الصحيح مابيتأثرش) | — | `TestThePerAddressCeilingAnswersQuicklyAndNeverBlocksAValidProof` |
| M98C-5 | اختبارات ناقصة: سقف الـ 600، ونفس الـ runner من عنوان تاني | Low | اتقفل | #174 | `TestFailuresCountPerRunnerAcrossAddressesAndNeverPerAddressForOthers` |
| M98C-6 | ملاحظات: سباق في سقف الصفوف، وصفّين لكل كتابة | Info | السقف اتشال، والباقي محدود ومقبول | — | — |
| M98A-1 | الدعوات: `resend` لدعوة admin بيرجّع رابط جديد لـ PAT من غير العامل الحالي، والرابط بيعمل حساب admin | Medium | اتقفل: الـ PAT بيترفض، والجلسة محتاجة العامل | #174 | `AdminGrantFollowUp_test.go` في `apps/server/internal/Modules/Identity/Test/E2E/` |
| M98A-2 | الفِرق: `POST /teams/{id}/members` على فريق عليه binding بدور admin بيرفع العضو لـ admin من غير العامل، ومسموح بـ PAT | Medium | اتقفل: الـ binding بيتقرا في نفس الـ transaction اللي قافلة الفريق، والعامل بيتأكد بره القفل وبعدين الإضافة بتتعاد. وربط admin على فريق فيه أعضاء محتاج العامل برضه | #174 | `AdminGrantFollowUp_test.go` في `apps/server/internal/Modules/Identity/Test/E2E/` |
| M98A-3 | دعوات admin المعمولة قبل الترقية بتفضل صالحة لحد 7 أيام | Low | خطر مقبول، مكتوب في ADR-0129 وفي `docs/install/upgrades.md` بالنسختين | #174 | — |
| M98A-4 | ترتيب الفحوص: الـ token بيشوف 404 للهدف الناقص قبل `SESSION_REQUIRED` | Info | مفيش تسريب جديد (الـ token بيقدر يقرا قايمة الأعضاء) | — | — |
| M98A-5 | سكربتات `deploy/` بتحط كلمة السر أو recovery code في argv بتاع `curl` | Low | اتقفل لمسارات الـ registration token (`--data-binary @-` أو ملف `0600`). باقي نداءات `deploy/smoke.sh` في M98A-9 | #174 | — |
| M98A-6 | `CurrentFactor` ناقص بيتحسب محاولة فاشلة لمستخدم MFA | Info | نفس سلوك باقي مسارات الـ step-up | — | — |
| M98A-7 | الدعوات: `resend` لدعوة admin كان بيأكد العامل (argon2) وهو ماسك قفل صف الدعوة، فـ 20 طلب متوازي من جلسة admin يمسكوا كل اتصالات الـ pool | Low | اتقفل: العامل بيتأكد بره القفل وبعدين الـ transaction بتتعاد (نفس شكل إضافة عضو لفريق) | #174 | اختبارات الـ resend في `AdminGrantFollowUp_test.go` |
| M98A-8 | العامل بيتستهلك (recovery code بيتحرق) والمنح ممكن يفشل بعدها بـ `AlreadyMember` أو حد الدعوات | Info | متساب: مش تخطّي، والمستخدم بيعيد المحاولة | — | — |
| M98A-9 | `deploy/smoke.sh` لسه بيبعت كلمة السر أو recovery code في argv لنداءات غير الـ registration token (تأكيد TOTP وإنشاء PAT) | Info | متساب في الـ backlog: سكربت CI بس، وموجود من قبل | — | — |
| M98E-1 | الـ masking (الإصلاح الأول): سلسلة CR/LF بتتحجز من غير حد وبوقت تربيعي (64 MiB في 40 ثانية و233 MiB ذاكرة) | Medium | اتقفل: المحجوز محدود بثابت، والوقت خطي | #174 | `TestRunsOfLineBreaksCostLinearTime` وقيد `Pending()` في الـ fuzz |
| M98E-2 | الـ masking: الصيغة الخام لسر أكبر من 4 KiB مالهاش تغطية بالـ blocks، فطباعة جزء منه بتعدّي | Medium | اتقفل | #174 | قطع البادئة واللاحقة، والطي على 64 و76 و80 في `Long_test.go` |
| M98E-3 | الـ masking: مسافة قبل نهاية السطر أو مسافة بادئة في base64 المقسوم بتسرّب | Low | اتقفل مع M98E-7 | #174 | `Wrapped_test.go` |
| M98E-4 | الـ masking: `Flush` بيصفّر الحالة، فسر مقسوم حواليه بيتسرّب (مفيش مسار حي) | Low | اتقفل: `Close` نهائي | #174 | — |
| M98E-5 | الـ masking: إعادة البناء لـ 50 سر بـ 32 KiB بتاخد 1.2 ثانية و600 MB | Low | اتحسّن: 0.59 ثانية و398 MB | #174 | `BenchmarkBuildLongSecrets` |
| M98E-6 | الـ masking: hash الـ blocks من غير مفتاح | Low | اتقفل: مفتاح عشوائي لكل Masker | #174 | — |
| M98E-7 | الـ masking: حد 16 بايت لسلسلة الفواصل بيعدّ المسافة البادئة، فـ base64 مقسوم بمسافة 16 أو أكتر (Helm `nindent 16`، PEM جوه YAML) بيتسرّب كله | Medium | اتقفل: 16 بايت نهايات سطور و256 مسافة أو tab، وسقف 256 KiB للمحجوز | #174 | `TestIndentedWrappedBlocksAreMasked` و`TestAMatchEndsAfterSeventeenLineBreakBytesOrTooManyBlanks` |
| M98E-8 | الـ masking: صيغ hex وURL وJSON مابتتحملش التقسيم على سطور (`xxd -p` بيقسم على 60) | Low | اتقفل للـ hex. URL وJSON حد مكتوب في الوثيقة | #174 | `TestWrappedHexLikeXxdIsMasked` |
| M98E-9 | الـ masking: سر 4096 بايت أو أقل بيتغطّى لما يتطبع كامل بس | Info | حد مكتوب في الوثيقة | — | — |
| M98E-10 | الـ masking: `Write` بعد `Close` بيسكت ويرمي البايتات | Info | اتقفل: `ErrStreamClosed` | #174 | `TestWritingToAClosedStreamFailsWithTheSentinel` |
| M98F-1 | Compose: «نفس الجهاز» في السيرفر هو نص العنوان، فنفس الجهاز بعنوان IP واسم DNS، أو port تاني، أو مؤسسة تانية، يشيل نفس اسم المشروع مرتين | Medium | اتقفل: الإضافة بتكتب `io.dhow.target` على كل service، وبترفض قبل `pull` وقبل `up` وقبل الرجوع لو أي حاوية للمشروع عليها id تاني (`COMPOSE_PROJECT_FOREIGN`). الحاويات من غير label بتتاخد (قرار Sabry). مراجعة مستقلة تانية ماطلّعتش تخطّي | #174 | `owner_test.go` في `apps/plugins/deploy-compose/internal/stack/`، وسيناريو e2e بهدفين |
| M98F-2 | Compose: هدفين بنفس الاسم وجهازين بترتيب معكوس بيعملوا deadlock، والخسران بياخد 500 بدل 409 | Low | اتقفل: الصفوف بتتاخد واحد واحد بترتيب (الجهاز، الـ port) | #174 | `TestTwoCreatesWithTheSameHostsInOppositeOrdersNeverDeadlock` (30 جولة، واتأكد إنه بيفشل من غير الترتيب) |
| M98F-3 | Compose: العمود المرآة مابيتحدّثش من النسخة الأقدم وقت ترقية تدريجية، فـ 409 من غير تفسير لحد ما الهدف يتعدّل | Low | مقبول ومكتوب في ADR-0131 (القرار 14) | #174 | — |
| M98F-4 | Compose: `--remove-orphans` بيشيل أي حاوية للمشروع على الجهاز، فمع تصادم الأسماء كل نشر بيشيل حاويات الهدف التاني (الـ volumes بتفضل) | Medium | اتقفل بنفس إصلاح M98F-1: الرفض بيحصل قبل أي `up` أو شيل | #174 | نفس اختبارات M98F-1 |
| M98F-5 | Compose: السيرفر بيقبل `_` في اسم المشروع والإضافة بترفضه، فالهدف بيتعمل وكل نشر بيفشل | Low | اتقفل: الطرفين بيستخدموا `jobspec.ValidComposeProject`، والواجهة كمان | #174 | `Environments.ProjectName_test.go` و`TargetDraft.test.ts` |
| M98F-6 | Compose: القاعدة لكل مؤسسة، والتحذير وقت الإقلاع بيكتب أسماء الأجهزة في السجل | Info | مكتوب في ADR-0131، والتصادم بين مؤسستين اتقفل بإصلاح M98F-1 | #174 | — |
| M98F-7 | `internal/archive`: `Unpack` بيقبل hard links وحروف تحكم و`Walk` بيرفضهم | Info | اتقفل: `Unpack` بيرفض الاتنين | #174 | اختبارات الرفض في `internal/archive/` |
| M98E-11 | الـ masking: سقف الـ 256 KiB كان بيتطبّق في آخر كل `Write`، فالناتج بيختلف حسب التقطيع، والقطع بيسيب المحجوز ظاهر | Low | اتقفل: القطع عند البايت نفسه في أي تقطيع وفي `Finder`، وبيغطّي المحجوز. اللي بعد السقف من نفس السر مابيتغطّاش، ومكتوب في الوثيقة | #174 | `TestTheHeldCapGivesTheSameOutputForEveryChunking` و`FuzzMaskerChunkingMatchesOneShot` |
| M98E-12 | الـ masking: 5 نهايات سطور ورا بعض بتنهي المطابقة (تراجع عن حد الـ 16 القديم) | Low | اتقفل: الحد رجع 16 | #174 | `TestAMatchEndsAfterSeventeenLineBreakBytesOrTooManyBlanks` |
| M98E-13 | الـ masking: سر متكرر الحروف (`a` × 4096) بيخلّي التغطية بطيئة (0.3 MB/s) على سجل الـ job نفسه | Low | متساب، موجود من قبل وبيبطّأ الـ job اللي عمله بس | — | — |
| M98E-14 | الـ masking: `xxd` و`hexdump -C` و`od` بأعمدة الـ offset والـ ASCII مابيتغطّوش لسر أكبر من سطر | Info | حد مكتوب في `docs/runner/run.md` | #174 | — |
| M98E-15 | الـ masking: مفيش over-masking جديد من تغيير الـ hex (hexdump وUUIDs وSHAs وأرقام) | Info | اتأكد بالتشغيل | — | — |
| M98E-16 | الـ masking: `ErrStreamClosed` مايتوصلّوش من أي مسار حي (`Logs/Writer.go` بيحرس بعلامته) | Info | اتأكد بالقراءة | — | — |
| M98B-1 | المؤسسات: حد الـ 20 بيتطبّق على الإنشاء بس، والملكية ممكن توصل بالنقل أو برفع الدور | Low | اتقفل بالتوثيق: `docs/install/configuration.md` بيقول إن الحد على الإنشاء بس (النقل محتاج مالك تاني والعامل الحالي) | #174 | — |
| M98B-2 | اختبار نطاق الـ `UPDATE` بيتعدّى بـ `RETURNING` وباسم schema وبـ `UPDATE` تاني في نفس الجملة | Low | اتقفل: الفاحص بيبص بين `WHERE` و`RETURNING` بس، وبيقبل اسم schema، وبيمسح كل `UPDATE`. لقى `MarkNotificationInboxRead` (نطاقه المستخدم) واتحط في قايمة السماح بسببه | #174 | `TestTheScopeCheckerCatchesEveryBypass` (14 حالة) في `Database/Migrations/QueryScope_test.go` |
| M98B-3 | الـ `UPDATE`s في `Rerun` و`Approve` بتاخد المؤسسة من الصف نفسه مش من الطلب، فالفلتر مابيضيفش عزل هناك | Low | اتقفل: `Rerun` و`Approve` و`Cancel` بيبعتوا مؤسسة الطلب | #174 | `TestRunUpdatesDoNothingForAnotherOrganization` في `Modules/Pipelines/Test/E2E/OrganizationScope_test.go` |
| M98B-4 | البريد: سياسة الـ relay الجديدة بترفض NAT64 حتى لو العنوان المضمّن عام، وده بيكسر تنصيب IPv6 بس | Low | اتقفل: NAT64 بيتقبل لو الـ IPv4 المضمّن مسموح | #174 | `TestTheRelayPolicyAcceptsNAT64OnlyWhenTheEmbeddedAddressPasses` في `apps/server/internal/Core/Mail/` |
| M98B-5 | البريد: الـ TLS handshake اليدوي سليم (اتجرّب بشهادة مش موثوقة وباسم غلط)، وناقصه اختبارين في الـ repo | Info | اتقفل | #174 | `TestImplicitTLSRefusesAnUntrustedCertificateBeforeAnyCredential` و`TestImplicitTLSRefusesACertificateForAnotherNameBeforeAnyCredential` في `apps/server/internal/Core/Mail/` |
| M98B-6 | الدخول: تقييم M97A-4 كـ oracle توقيت لمهاجم من غير دخول | Low | خطر مقبول: بيكشف إن الحساب في مؤسسات كتير بس، والـ throttle بالبريد بيحدّه لحوالي 5 عينات في الساعة | — | — |
| M98B-7 | الإشعارات: `Settled` بيرجع ساكت لو `OrganizationID` فاضي | Info | اتقفل: warning بـ id العنصر. من غير اختبار | #174 | — |
| M93-1 | الـ migrator: القفل على اتصال والـ migration على اتصال تاني، فسيرفر اتقتل في نص migration بيسيب backend يتيم، والتشغيل الجاي بيبدأ نفس الـ migration فوقه (`deadlock detected` في migration 42، أو مسح فهرس لسه بيتبني) | Medium | اتقفل (ADR-0134): قفل تشغيل على نفس اتصال الـ migration، والتشغيل الجاي بيستنى اليتيم | #174 | `TestUpWaitsWhileAnotherSessionStillRunsAMigration` في `apps/server/internal/Database/Migrations/`، وسيناريو الفوضى `TestKillingTheServerInTheMiddleOfAMigrationStopsClosedAndTheNextStartFinishesIt` (أخضر في workflow `chaos` على `a0b2867`) |
| M93-2 | فحص الـ registry الجديد في الـ runner (M97B) كسر الـ demos والـ chaos: الـ registry المحلي عنوانه خاص، و`localhost` بيتحل لـ `127.0.0.1` و`::1` والاتنين لازم يتسمحوا | Info | اتقفل في إعدادات الاختبارات: عنوان ثابت للـ registry في الـ demos ومسموح للـ runner، و`::1/128` في الـ chaos. سلوك المنتج صح ومكتوب في `docs/runner/configuration.md` | #174 | workflows `demo` و`chaos` |
| M98F-8 | Compose: release اتجهّز بإضافة أقدم (قبل الـ label) ملف الـ override بتاعه من غير label، فـ `verify` بيرفضه، وأول نشر بعد الترقية لو فحصه فشل مايقدرش يرجع | Low | backlog: مفيش نسخة منشورة قبل التغيير ده، فالحالة مش موجودة عند حد. تتراجع قبل أول tag | — | — |
| M98F-9 | Compose: سطر تحذير من Docker في ناتج `docker ps` بيتقرا كحاوية، فالرفض بيطلع `COMPOSE_PROJECT_FOREIGN` بدل `UNVERIFIED` (بيقفل مقفول، الرمز بس مضلّل) | Info | backlog | — | — |
| M98F-10 | Compose: السيرفر بيقبل `a//b` و`dhow-override.yaml` كاسم ملف compose والإضافة بترفضهم وقت النشر، فالخطأ بييجي متأخر | Info | backlog | — | — |
| M92-13 | النسخ الاحتياطي: مفيش قفل بين تشغيلين لـ `backup create` في نفس الوقت. في نفس الثانية التاني بيفشل على `O_EXCL`، وفي ثواني مختلفة الاتنين بيكمّلوا وبيعملوا prune مع بعض | Low | backlog (قفل على مجلد النسخ). مفيش اختبار | — | — |
| M98B-8 | نطاق الـ `UPDATE`: الفاحص بيغطّي الـ modules اللي في الـ batch بس. توسيعه لباقي الـ modules هيلمس حوالي 38 استعلام (Sources وSecrets وArtifacts 8 لكل واحد، وRunners 5، وIdentity 3، وEnvironments 2، وAlerts وTokens وIngest واحد لكل واحد) | Low | backlog: دفاع في العمق، والمراجعة أكدت إن العزل الفعلي سليم في الـ 22 module | — | — |
| M45-1 | GitHub App: إثبات ملكية الـ installation كان «ظاهرة في `/user/installations`» بس، فمتعاون على مستودع يقدر يربط installation مش بتاعته | Medium | اتقفل: الحساب الشخصي لازم `account.id` يساوي id المستخدم من `GET /user`، والمنظمة لازم عضوية `active` بدور `admin`. والـ manifest بقى يطلب `members: read`، والخطأ `GITHUB_INSTALLATION_NOT_YOURS` | #174 | `GitHubAdmin_test.go` في `apps/server/internal/Modules/Sources/Test/E2E/` (متعاون بس، وعضو مش admin، وadmin معلّق، وحساب شخصي لحد تاني: مرفوضين) |
| M45-2 | GitHub App: ربط مستودع عام بره الـ installation (الفحص كان `GET /repositories/{id}` بس) | Medium | اتقفل: المستودع لازم يكون في `GET /installation/repositories` (أول 500 مستودع)، والـ token المتصكّ لازم يشيل نفس الـ id بالظبط | #174 | `GitHubHardening_test.go` في `apps/server/internal/Modules/Sources/Test/E2E/` |
| M45-3 | GitHub App: جلب تعريف الـ pipeline وعنوان الـ clone بالاسم المخزّن `FullName`، والـ token محدود بالـ id | Low | اتقفل جزء: المحتوى بقى بالـ id، وعنوان الـ clone من اسم بيتجاب وقتها. نداءات الـ ref والـ PR والـ check-run لسه بالاسم المخزّن، والتحويل مرفوض فبتفشل مقفول (مكتوب في ADR-0135) | #174 | `GitHubHardening_test.go` |
| M45-4 | GitHub App: عرض مستودعات الـ installation وربط أي واحد منهم محتاج `project.manage` بس (maintainer أو API token)، مش `git.connect` | Low | مقبول، مكتوب في ADR-0135 وفي دليل Git بالنسختين: اللي ربط الـ installation وافق على مستودعاتها للمؤسسة | #174 | — |
| M45-5 | GitHub App: كل بداية تنصيب أو manifest بتضيف صف في `"GitSetupFlows"` من غير حد ولا تنضيف | Low | اتقفل: 20 في الساعة لكل مستخدم، والصفوف المنتهية بتتقاعد soft | #174 | `GitHubHardening_test.go` |
| M45-6 | GitHub App: الـ user token اللي جه من كود OAuth كان بيترمي من غير إلغاء عند GitHub (عمره حوالي 8 ساعات) | Info | اتقفل: بيتلغي بـ `DELETE /applications/{client_id}/token` بعد الإثبات | #174 | اختبار على GitHub الوهمي في `apps/server/internal/Modules/Sources/Test/E2E/` |
| M45-7 | GitHub App: الـ API token المتخزّن في الذاكرة (50 دقيقة) مابيتشالش لما الاتصال يتلغي أو يتعلّق | Info | اتقفل: بيتشال مع الإلغاء والتعليق | #174 | اختبار في `apps/server/internal/Modules/Sources/Test/E2E/` بيتأكد إن token جديد بيتصكّ بعد التعليق وفكّه |
| M45-8 | GitHub App: إعادة delivery صحيحة بعد نافذة الـ dedupe بتعيد تقييم الحالة الحالية من GitHub | Info | ملاحظة من غير إجراء: مفيش run على sha قديم، ومحتاجة توقيع صحيح | — | — |
| M45-9 | GitHub App: PR من fork بسياسة `automatic` بياخد token `contents:read` للمستودع الأساسي في خطوة الـ checkout بس | Info | موثّق في ADR-0135 وفي دليل Git بالنسختين. عزل الـ tmpfs بين خطوة الـ checkout وخطوات المستخدم ماتتبّعش في المراجعة | #174 | — |
| M46-1 | GitLab: تدوير الـ project token من instance-ين في نفس الوقت بيلغي عيلة الـ token كلها (GitLab بيلغي القديم فورًا) | Medium | اتقفل: كل صف بيتحجز بـ `"ApiTokenRenewingUntil"` (10 دقايق) تحت `FOR UPDATE SKIP LOCKED`، والتدوير بيشتغل بس تحت الـ advisory lock، والـ token الجديد بيتخزّن فور الرد. ولو الـ token ضاع: حالة `gitlab_token_lost` وaudit `project.repository_token_lost` | #174 | `GitLabHardening_test.go` في `apps/server/internal/Modules/Sources/Test/E2E/` |
| M46-2 | GitLab: أي خطأ في فحص الـ head (401 أو 403 أو 5xx أو timeout) بيرجّع 503 لكل webhook، وGitLab بيقفل الـ hook بعد تكرار الفشل | Medium | اتقفل: 401 و403 بيعلّموا الـ token ضايع ويقبلوا الـ delivery بملاحظة `head_check_skipped` في `"WebhookDeliveries"."Note"`، و5xx و429 وانقطاع الاتصال بيفضلوا 503. والفحص بقى بعد الـ dedupe | #174 | `GitLabHardening_test.go` و`GitLabHook_test.go` |
| M46-3 | GitLab: في مسار OAuth، host وport الـ SSH جايين من رد الـ instance من غير مطابقة مع host الـ BaseUrl | Low | اتقفل: لازم host الـ `ssh_url_to_repo` يساوي host الـ BaseUrl، وإلا `VALIDATION_FAILED` قبل ما أي حاجة تتعمل عند GitLab. instance بـ `gitlab_ssh_host` مختلف بيمشي بالمسار اليدوي | #174 | `GitLabHardening_test.go` |
| M46-4 | GitLab: التراجع عن ربط فشل والـ unlink مابيلغوش الـ project token عند GitLab (بيفضل صالح لحد 364 يوم) | Low | اتقفل: الاتنين بيلغوه بـ `DELETE /personal_access_tokens/self` (best effort ومعاه log)، والوثائق بتقول إن المفتاح والـ webhook بيفضلوا عند GitLab | #174 | `GitLabHardening_test.go` |
| M46-5 | GitLab: `code` و`state` بيفضلوا في شريط العنوان والـ history بعد الفشل | Low | اتقفل: الصفحة بتشيل الـ query بـ `history.replaceState` قبل الـ POST | #174 | `apps/web/Src/Modules/Projects/Pages/GitLabCallbackPage.test.tsx` |
| M46-6 | GitLab: التدوير بيشتغل جوه ticker الصيانة بالتسلسل (لحد 50 مستودع × 30 ثانية)، فـ GitLab بطيء يأخّر إنشاء partitions الـ webhooks دقايق | Low | في الـ backlog: goroutine وticker لوحدهم | — | — |
| M46-7 | GitLab: الـ project token بـ `api` ودور Developer (أقل حاجة تكتب commit status)، فيقدر يدفع على الفروع غير المحمية | Info | في الـ backlog: يتكتب نطاق الضرر في الدليل. الـ token مختوم لكل مشروع | — | — |
| M46-8 | GitLab: فحص `application.uid` كان بيتخطّى لو GitLab مارجّعوش، والـ limiter كان اختياري | Info | اتقفل: uid ناقص أو مختلف بيترفض بـ `GITLAB_FLOW_INVALID`، و`NewService` بيفشل من غير limiter | #174 | `GitLabHardening_test.go` |
| M46-9 | GitLab: أي مدير مشروع (وPAT) يقدر يعرض عناوين الـ instances المسجّلة والـ redirect URI | Info | في الـ backlog: يتكتب في الدليل. مقبول | — | — |
| M45-10 | GitHub App (جولة 2): القراية والكتابة بالاسم المخزّن أو بـ token مش محدود بالمستودع | Low | اتقفل: كل نداء بـ token محدود بـ `repository_ids` للمستودع ده، والاسم بيتجاب بالـ id ويتحدّث، والمستودع اللي اتشال من الـ installation بيترفض | #174 | `TestRefsPullRequestsAndCheckRunsFollowARenameByIdAndNeverTouchTheOldName` و`TestARepositoryRemovedFromTheInstallationIsNeitherReadNorReportedNorRunEvenWhenPublic` |
| M45-11 | GitHub App (جولة 2): `403` من نداء العضوية (الـ App ناقصه `members: read`) كان بيطلع `NOT_YOURS` | Low | اتقفل: كود `GITHUB_MEMBERS_PERMISSION_MISSING` (409) برسالة وحل بالنسختين، ولسه بيفشل مقفول | #174 | `TestFailuresOfTheUserAndMembershipCallsRefuseTheBindingWithTheRightCode` |
| M45-12 | GitHub App (جولة 2): قايمة المستودعات بتقف عند 500 من غير ما تقول | Low | اتقفل: البحث لحد 100 صفحة، وبعدها `GITHUB_REPOSITORIES_TOO_MANY`، والرد فيه `Truncated` | #174 | `TestARepositoryBeyondTheFirstFiveHundredIsLinkedAndTheListSaysItIsCut` و`TestAnInstallationTooBigToSearchFailsClosedWithAClearCode` |
| M45-13 و M45-14 | GitHub App (جولة 2): ملاحظتين Info | Info | مكتوبين في ADR-0135 من غير تغيير كود | #174 | — |

## المراجعات

| المراجعة | التاريخ | النطاق | النتيجة |
|---|---|---|---|
| M7 (بند 2 في M9.6) | 2026-12-03 | الإشعارات، وبث الأحداث، و`/about` و`/system/doctor`، والمساعدة، والواجهة (CSP وTrusted Types)، والعزل بين المؤسسات في مسارات M7 | مفيش Critical ولا High ولا Medium. 3 Low |
| M11.2 (نافذة البروتوكول) | 2026-12-03 | بوابة دخول الـ runner في السيرفر، وعميل الـ runner، وADR-0126 | مفيش تجاوز للدخول ولا تشغيل مكرر. 3 Low وواحد Info، واتصلّحوا قبل الدمج |
| M9.5 (جرد الـ fuzz، مش مراجعة) | 2026-12-03 | 106 مدخل بيقبل بيانات من برّه، و35 target جديد، كل واحد 60 ثانية | Medium واحد اتقفل، واتنين Low اتقفلوا، وواحد Low مفتوح |
| M9.1 (النسخ الاحتياطي، 3 مراجعات) | 2026-12-03 | `internal/backup` وأوامر `dhow-server backup`، وADR-0121. المراجع مستقل وبيقرا بس، وكل جولة إصلاح اتراجعت تاني | مفيش Critical ولا High. 3 Medium اتقفلوا (واحد منهم احتاج جولتين)، و7 Low: 4 اتقفلوا، واتنين اتقفل جزء منهم، وواحد مفتوح |
| M9.7-A (الدخول والصلاحيات) | 2026-12-03 | الإعداد والدخول والـ throttle وMFA وOIDC والجلسات وCSRF و`Guard` و`policy.Can` وجدول المسارات والـ PATs والأعضاء والدعوات. من غير قاعدة، فمفيش E2E ولا قياس توقيت | اتراجعت. 2 Medium و3 Low وواحد Info |
| M9.7-B (العزل بين المؤسسات في الـ API) | 2026-12-03 | الـ 22 module كلهم، من المسار للاستعلام، وحقول الـ body اللي بتشيل ids. من غير قاعدة | اتراجعت. مفيش Critical ولا High ولا Medium ولا Low. 2 Info |
| M9.7-C (الـ sandbox وقناة الـ runner) | 2026-12-03 | سطر `podman create` والتحقق بعده، وseccomp، والـ checkout، والـ egress، والهوية والـ journal، وبوابة الـ runner والـ lease والـ blobs في السيرفر. قراءة وتتبّع، من غير Podman | اتراجعت. 3 Medium و2 Low |
| M9.7-D (SSRF والـ webhooks والـ pipelines) | 2026-12-03 | `netguard`، وعناوين الإشعارات، وتثبيت الصور، والـ webhook الداخل، و`gitsource`، و`pipelinespec` وCEL. والأربع مداخل اللي جرد الـ fuzz أجّلهم | اتراجعت. 2 Low وواحد Info. المداخل الأربعة: 3 محتاجين fuzz target صغير (`Core/Oidc/Github.go` و`Core/Settings/Codec.go` و`apps/runner/internal/Identity`)، وواحد لأ |
| M9.7-F (النشر بـ SSH وCompose) | 2026-12-03 | نقل SSH ومفاتيح الـ host، وبناء الأوامر البعيدة، ومحرك الإصدارات، و`internal/archive`، وسياسة Compose والفحص بعد الحل، وجانب السيرفر. واتجرّب `docker compose config` الحقيقي | اتراجعت. واحد Medium و3 Low وواحد Info. إصلاح M95-1 ثابت |
| M9.7-E (الأسرار والمفاتيح) | 2026-12-03 | الـ envelope وسلسلة المفاتيح، وmodule الأسرار، والتوصيل للـ jobs، والـ masking وفحص الـ artifacts، ومسارات السجل والتدقيق والإشعارات، وملفات Compose وsystemd، وأدوات فحص التسريب. واتجرّب الـ masking على نسخة جانبية | اتراجعت. واحد Medium و3 Low و2 Info |
| M9.7 (المجموع) | 2026-12-03 | ست مناطق بست مراجعين بسياق نضيف. النسخ الاحتياطي اتراجع 3 مرات في M9.1 | مفيش Critical ولا High. 7 Medium و13 Low و8 Info. كله قراءة وتتبّع من غير قاعدة ولا Podman، فاللي مكتوب عليه «مش متجرّب» لازم يتثبت باختبار وقت الإصلاح |
| M9.4 (اختبارات الحمل، مش مراجعة) | 2026-12-03 | سبع سيناريوهات بحجم `small` على جهاز التطوير | مفيش خطأ صحة. 3 ملاحظات من الأرقام (M94-1 لـ M94-3) |
| M9.2 (تشغيل النسخ الاحتياطي) | 2026-12-03 | المفتاح في المثبّت، والحد والاحتفاظ، والـ timer، و`migrate dry-run --against-backup`، ووثيقة النسخ. مراجع مستقل بقراءة بس | مفيش Critical ولا High. واحد Medium (M92-1) و6 Low و5 Info، وكلهم اتقفلوا قبل الدمج |
| M9.8: الـ throttle (جولتين) | 2026-12-03 | `Runners.Throttle.go` وADR-0132، بتشغيل على PostgreSQL 18 وقياس توقيت و`EXPLAIN` | الهدف اتحقق. واحد Medium (M98C-1) اتقفل بتغيير التصميم، و4 Low (اتنين اتقفلوا واتنين مقبولين في الـ ADR) وواحد Info |
| M9.8: الـ runner driver | 2026-12-03 | مخزن الصور و`gvisor` وفحص الـ registry، وADR-0130. واتجرّب على Podman 4.9.3 حقيقي | التجربة الحقيقية كشفت خطأين في المسح (صورة بأكتر من tag، وحجم محسوب مرتين) واتصلّحوا. لسه: التشغيل على Podman 5.4 في الـ CI |
| M9.8: الـ step-up (جولتين) | 2026-12-03 | إنشاء registration token ومنح admin، وADR-0129. الجولة التانية قراية بس، بسياق نضيف، على الـ commits الستة | الجولة 1: 2 Medium (M98A-1 وM98A-2: مسارين منح ناقصين) و2 Low و2 Info، وكل Medium اتقفل. الجولة 2: مفيش Critical ولا High ولا Medium ولا مسار منح فاضل، وواحد Low (M98A-7، اتقفل) و2 Info (M98A-8 وM98A-9) |
| M9.8: الـ masking (تلات جولات عدائية) | 2026-12-03 | `apps/runner/internal/Masking` و`Logs`. بتشغيل: 1.62 مليون حالة مقارنة بالتقطيع، و1.32 مليون مقابل بحث مرجعي، و`-race`، وقياس وقت | الجولة 1: 2 Medium في الإصلاح نفسه و4 Low. الجولة 2: واحد Medium جديد (M98E-7) وواحد Low و2 Info. الجولة 3: مفيش Medium، و3 Low و3 Info. كل Medium اتقفل، وحالات المراجع اتشغّلت تاني على الكود الأخير ونجحت |
| M9.8: إصلاحات السيرفر الصغيرة | 2026-12-03 | سبع commits: ترتيب أقفال الدخول، و`netguard` على SMTP، وشرط `if:`، ونطاق الـ `UPDATE`، وحد المؤسسات، وfuzz. بتشغيل على PostgreSQL 18 | مفيش Critical ولا High ولا Medium. 4 Low و3 Info (M98B). الـ TLS handshake اليدوي اتجرّب وطلع سليم |
| M9.8: Compose (مراجعة تانية للإصلاحات) | 2026-12-03 | الـ commits الخمسة بتاعة فحص المالك وترتيب الأقفال وقاعدة الاسم والأرشيف. بتشغيل Docker 29.9.3 وCompose 5.7.1 | مفيش تخطّي لفحص المالك (include وextends وprofiles وlabel من الصورة وcontainer_name كلهم اتجرّبوا أو اتقروا). مفيش Critical ولا High ولا Medium. واحد Low و2 Info (M98F-8 لـ M98F-10) |
| M9.3: أول تشغيل للفوضى والـ drill في الـ CI | 2026-12-03 | workflows `chaos` و`demo` على الـ branch | واحد Medium حقيقي في قفل الـ migration (M93-1، اتقفل بـ ADR-0134)، وكسر في إعدادات الاختبارات بسبب فحص الـ registry الجديد (M93-2) |
| M9.8: Compose | 2026-12-03 | الـ commits الخمسة وADR-0131 والـ migrations. بتشغيل `docker compose` الحقيقي (v5.7.1) و`make upgrade-test` | الـ labels وmounts الصور والأرشيف والـ migrations سليمين. 2 Medium مترابطين (M98F-1 وM98F-4) و3 Low و2 Info |
| حملة الـ fuzz بـ 60 دقيقة (تشغيل يدوي، مش مراجعة) | 2026-12-03 و2026-12-04 | 101 target، كل واحد 60 دقيقة، job يدوي على الـ branch | 4 crashers: واحد Medium (M95-6) و3 Low (M95-5 وM95-7 وM95-8)، وكلهم اتقفلوا بـ seed في `testdata/fuzz/` و120 ثانية fuzz بعد الإصلاح من غير crasher جديد |
| M4.5: GitHub App (جولة واحدة) | 2026-12-03 | الـ commits التسعة وADR-0135، قراية بس بسياق نضيف | مفيش Critical ولا High. 2 Medium (M45-1 وM45-2) اتقفلوا، و3 Low و4 Info. ماتجرّبش على GitHub حقيقي |
| M4.6: GitLab (جولة واحدة) | 2026-12-03 | الـ commits العشرة وADR-0136، قراية بس بسياق نضيف | مفيش Critical ولا High. 2 Medium (M46-1 وM46-2) اتقفلوا، و4 Low و3 Info. ماتجرّبش على GitLab حقيقي |
| M4.5: GitHub App (جولة 2) | 2026-12-04 | إصلاحات M45-1 وM45-2، قراية بس | الـ 2 Medium اتقفلوا. 3 Low (M45-10 لـ M45-12) اتقفلوا، و2 Info في الـ ADR |
| M4.6: GitLab (جولة 2) | 2026-12-04 | الشجرة المضمومة بعد الـ rebase فوق M4.5، قراية بس | M46-1 اتقفل في الأغلب وM46-2 لـ M46-5 وM46-8 اتقفلوا. مفيش Critical ولا High ولا Medium جديد. 5 Low (token بيتعلّم ضايع بعد سباق مع التدوير، و`403` بيقفل الـ token، والـ lease أقصر من دورة التدوير، وGitLab قديم من غير self-rotate، وتراجع بعد commit) و6 Info. بيتصلّحوا |
| M10.2: هندسة الـ releases | 2026-12-04 | `deploy/release` و`release-gates.yml` وحزمة Compose، قراية بس | واحد High (خطوة الـ gates بتعدّي لو الأداة فشلت) وواحد Medium (فحص الـ CI بيقبل أي branch) و9 أقل. كلهم اتقفلوا ما عدا واحد مقبول في ADR-0140 |
| M10.3: الـ feed الموقّع (جولة 1) | 2026-12-04 | `internal/updatefeed` و`deploy/release/feed` والـ workflows، قراية بس | 3 High (تسميم أرقام النسخ والانتهاء، والموقّع الأونلاين بيثق في metadata مش متحقّق منها، والـ client بيثق في root مخزّن) و5 Medium و6 Low وواحد Info. الإصلاحات دخلت، والجولة التانية شغّالة |
| M10.5أ: محرك التحديث | 2026-12-04 | `internal/updater` وأمر `dhow-server update`، قراية بس | مفيش Critical ولا High. 4 Medium (طلب rollback من ملف بيكتبه `dhow`، وrollback بـ context ملغي، وملكية المجلدات، والـ dry run مش هيقدر يقرا النسخة) و7 Low وواحد Info. بيتصلّحوا قبل الضم |

## التفاصيل

### M7R-1: بريد الإشعار بيوصل لعضو اتشال من المؤسسة
- **المكان:** `apps/server/internal/Modules/Notifications/Notifications.Mail.go` (`Deliver`)، والاستعلام `GetNotificationUser` في `Queries/Notifications.sql`.
- **المسار:** عضو بيتحدد كمستلم وبيتكتب له صف في الـ outbox. المؤسسة بتشيله قبل ما الـ worker يبعت. `Deliver` بيتأكد إن المستخدم موجود ومش متعطّل بس، ومابيتأكدش إنه لسه عضو في المؤسسة. و`onMemberGone` مابيلغيش صفوف الـ outbox المعلّقة.
- **الأثر:** العضو اللي اتشال بيوصله بريد فيه اسم المشروع والبيئة والـ ref، لحد ما محاولات الإرسال الخمسة تخلص. مفيش أسرار ولا سجلات.
- **التأكيد:** اتقرا المسار كله، واتأكد الاستعلام في الجلسة الرئيسية. ما اتعملش اختبار بيثبته.
- **الإصلاح:** `Deliver` يتأكد من العضوية النشطة في مؤسسة الصف، أو `onMemberGone` يلغي الصفوف المعلّقة للمستخدم.
- **الاختبار المطلوب:** عضو maintainer، ونشر فاشل بيتعمل له صف، والعضو بيتشال قبل ما الـ worker يشتغل: الـ mailer مايستلمش حاجة.
- **اللي اتعمل (#173):** `Deliver` بيسأل استعلام جديد `NotificationMemberActive` (بـ `UserId` و`OrganizationId` مع بعض) قبل الإرسال. لو العضو اتشال، الصف بيتقفل بـ `CodeNoRecipient` نهائي ومابيتعادش. الصفوف المعلّقة مابتتلغيش في `onMemberGone`، لأن الفحص وقت الإرسال كفاية وأبسط.

### M7R-2: الـ inbox بيفلتر بعضوية المؤسسة بس
- **المكان:** `Notifications.Inbox.go` (`ListNotificationInbox`).
- **الوضع:** كل عضو في المؤسسة بيقرا كل مشاريعها دلوقتي (`ProjectRead` للـ viewer كمان)، فمفيش تسريب.
- **إمتى يبقى ثغرة:** لو اتضافت صلاحية قراءة على مستوى المشروع. ساعتها الفلتر لازم يتضاف وقت العرض.
- **التأكيد:** المراجع ما تتبّعش المسار للآخر.
- **المطلوب:** سطر في أي ADR بيضيف تقييد قراءة على المشروع بيشاور على البند ده.

### M7R-3: تنزيل السجل الجاري بيكمّل بعد شيل العضو
- **المكان:** `Jobs.LogRaw.go` (`RawLog.Serve`).
- **الوضع:** التنزيل ليه مهلة 30 دقيقة (`LogDownloadMaxDuration`) من غير إعادة فحص للصلاحية وهو شغّال. الجلسة بتتفحص عند فتح الطلب بس.
- **الحالة:** موثّق في `docs/security-model.md` §15.2 كخطر مقبول. المراجع ما قدرش يثبت تجاوز أكبر من الموثّق.

### M112-1 لـ M112-4: نافذة بروتوكول الـ runner
- **M112-1:** الـ headers `Dhow-Protocol-*` في الرد مش موثّقة، فـ proxy بيفك الـ TLS يقدر يثبّت runner على النسخة السابقة. النهارده النافذة فيها رقم واحد (1) فمفيش حاجة مكشوفة. **القاعدة الملزمة في ADR-0126:** أي رفع بروتوكول بيصلّح ثغرة بيرفع `ProtocolMin` في الـ runner وبيشيل النسخة المصابة من نافذة السيرفر في نفس الإصدار. واتضاف اختبار: رفض مزوّر بـ `Selected=N-1` قدام runner حدّه الأدنى N بيرجّع `ProtocolError` ومابيبعتش N-1.
- **M112-2:** الـ runner بعد النزول بيرجع يجرّب أعلى نسخة بعد `ProtocolRetryAfter` (10 دقايق)، وبيكتب WARN عند النزول. والسيرفر بيكتب INFO لما يقبل بروتوكول أقدم من الحالي.
- **M112-3:** اتضافت حالات الـ headers المكررة والقيم الغلط ومسار الـ blob. والسيرفر بقى بيرفض الطلب اللي فيه أكتر من header `Dhow-Protocol`.
- **M112-4:** أي طلب من غير دخول بيعرف الحد الأدنى والحالي. أرقام ثابتة، ومقبول.
- **ما اتراجعش:** الـ handlers اللي ورا البوابة، وتثبيت مفتاح السيرفر والـ TLS، والسلوك تحت الحمل.

### M94-1 لـ M94-3: ملاحظات اختبارات الحمل
- **M94-1:** `Runners.Throttle.go` بيحسب المحاولة فشل قبل ما تتأكد (`reserve`) وبيرجّعها لو نجحت (`refund`). فلو أكتر من `RunnerAuthFreeAttempts` (20) runner من نفس العنوان بيدخلوا في نفس اللحظة، الزيادة بتترفض بـ `INVALID_RUNNER_CREDENTIALS` مع إن بياناتها سليمة. القياس: 30 runner اترفض منهم 6 طلبات، و200 runner اترفض 441 طلب وكلهم دخلوا بعد إعادة المحاولة في 6.4 ثانية. **الأثر:** مزرعة runners ورا NAT واحد بتتأخر عند إعادة التشغيل، ورسالة الخطأ بتضلّل. مفيش تجاوز. **الإصلاح المقترح:** عدّ المحاولات الجارية لوحدها بحد أعلى، أو كود مختلف للرفض بسبب الحد. يتعاد بـ `make load LOAD_ARGS="-scale small -scenarios runners -runners 200"`.
- **M94-2:** runner واحد عمل 9,063 طلب `Lease` في 5 ثواني واترفض منهم 9,054 بـ `RESOURCE_EXHAUSTED`. الحد موجود وأشد من 50 في الثانية المكتوبة في ADR-0042. محتاج قراءة للكود عشان الرقم المكتوب والمنفّذ يتطابقوا.
- **M94-3:** قدام receiver بيرد 500، قاطع الدايرة بيقف بعد 10 أو 11 طلب، و490 من 500 إشعار بيتحوّلوا `dead`. مفيش صف ضايع. السلوك مقصود (القناة بتتعطّل)، بس أثره على انقطاع قصير عند المستلم يتكتب في وثائق الإشعارات.

### M95-1 لـ M95-4: اللي طلّعه الـ fuzz
- **M95-1:** `resolved.Check` (الفحص التاني بعد ما Compose يحل الملف على الهدف، ADR-0096) كان بيفحص قايمة أقصر من سياسة المصدر: مافيهاش `userns_mode` و`cgroup` و`cgroup_parent` و`runtime` و`sysctls` و`group_add` و`extra_hosts` و`logging` والـ hooks، ولا `secrets` و`configs` اللي بتقرا ملف من الجهاز. الفحص ده موجود عشان يمسك الحالات اللي الـ parser بتاعنا وCompose بيختلفوا فيها، فأي اختلاف كان هيعدّي بالمفاتيح دي. **الإصلاح:** الفحص بقى يشغّل نفس قواعد المصدر (`policy.UnsafeRule`) على كل service، فالقايمتين مابقوش يفترقوا، و`secrets` و`configs` لازم يبقوا ملف جوه مجلد الإصدار (حتى مع اختيار المدير). واتجرّب على `docker compose` حقيقي: الملفات المقبولة لسه بتعدّي.
- **M95-2 وM95-3:** `169.254.169.254\x00` كان بيعدّي من فحص عناوين الـ metadata في host البريد (Go بيرفضه وقت الاتصال، والمدير بس هو اللي بيكتبه)، و`https://:443` كان بيتقبل كعنوان سيرفر عند الـ runner. الاتنين اتصلّحوا باختبار.
- **M95-4:** قيمة فيها علامات تنصيص في `runner.env` كانت بتتغيّر مع أول إعادة كتابة. **الإصلاح:** الملف بيقراه systemd (`EnvironmentFile=`) وCompose، مش داو بس، فالقاعدة بقت على قراءة systemd: القيمة بتتكتب زي ما هي لو مافيهاش علامة تنصيص ولا `\` ولا مسافة في الأول أو الآخر (فالملفات الموجودة مابتتغيّرش)، وغير كده بتتكتب بين علامتين مفردتين، أو بين علامتين مزدوجتين مع escape لو فيها علامة مفردة. و`Unquote` بقى يفك الـ escape جوه العلامتين المزدوجتين، والـ runner بيقرا بنفس الدالة. الباقي: قيمة فيها علامة مفردة و`$` مع بعض في `.env` بتاع Compose ممكن Compose يفسّر الـ `$` (حالة نادرة، وقيم المثبّت مافيهاش الاتنين).
- **مقبول:** جسم البريد اللي فيه `\r\n` بياخد سطر فاضي زيادة، و`https://host:99999` بيتقبل وبيفشل وقت الاتصال.
- **M95-5 لـ M95-8 (حملة الـ 60 دقيقة):** أربع crashers من 101 target. M95-6 هو الوحيد اللي ليه شكل حقن (بريد الـ proxy بيتكتب في ملف Caddy وnginx)، بس مابيوصلوش غير المشغّل نفسه وهو root. الباقي ثبات round-trip. كل واحد اتصلّح في الكود المشترك، ومدخله بقى seed بيتشغّل مع الاختبارات العادية.

### M91-1 لـ M91-10: مراجعات النسخ الاحتياطي
- **الجولة 1 (F1 لـ F11):** 3 Medium. (F1) لو `pg_restore` فشل بعد المسح، الرسالة ماكانتش بتقول إن القاعدة فاضية. (F2) نسخة من غير `database.pgdump` كانت بتعدّي `verify`. (F3) `restore` كان بيكتب ملفات الإعدادات في أي مسار مكتوب في الـ manifest. الـ 3 اتصلّحوا، ومعاهم 5 Low و3 Info (مفاتيح بصيغ مش دقيقة، وقطع chunk كامل، وكلمة السر في الـ argv، ومجلد التجهيز جنب الملف).
- **الجولة 2 (N1 لـ N6):** إصلاح F3 كان قايمة منع وطلعت ناقصة (`/root/.bashrc`، و`/home/<user>/.ssh`، و`/var/run`). اتبدّلت بقايمة سماح: `/etc/dhow` و`--in-place-root`. واتصلّح: الفحص قبل المسح (N2)، وإعادة فحص المجلد قبل `OpenRoot` (N3)، ونص `pg_restore` (N5)، وملف binary بـ 52 MB اتعمله commit بالغلط (N6، ومادخلش الـ branch).
- **الجولة 3:** قايمة السماح سليمة (`/etc/dhow2` و`/etc/dhow/../x` و`/` و`/etc` بيترفضوا). 4 Low جداد (M91-6 لـ M91-9) اتصلّحوا في الجلسة الرئيسية، و`--in-place-root` بقى لازم مسار مطلق.
- **اللي فاضل في M9.8:** `os.Root` على مجلد التجهيز (M91-7)، والمشي بـ `openat(O_NOFOLLOW)` على مجلدات الوجهة (M91-9)، وفحص مجلد `--out` في `create` (M91-10). الافتراضيات (`/etc/dhow` و`/var/lib/dhow-update/backups`) سليمة في التلاتة.
- **ملاحظة لـ M9.2:** الملفات المسترجعة ملك اللي شغّل الأمر. في Compose ملف سلسلة المفاتيح لازم يبقى ملك مستخدم الحاوية، فتمرين الاسترجاع (M9.3) لازم يشغّل `doctor` بعد الاسترجاع ويتأكد من أمر الـ `chown`، أو `restore` يحافظ على الـ uid والـ gid لما يشتغل كـ root.
- **مقبول ومكتوب في ADR-0121:** صاحب مفتاح النسخ يقدر يشغّل SQL بصلاحيات مستخدم القاعدة، و`--in-place-root` بيقبل أي مجلد بعمق 2، وسطور `pg_dump` بتتطبع بحد 300 حرف.

### M97A لـ M97F: المراجعة الداخلية المستقلة (M9.7)
- **الطريقة:** مراجع لكل منطقة بسياق نضيف وقراءة بس، ماشي على قوايم §12.4 و§13.4 و§14.4 و§15.4 و`docs/security/auth-review-checklist.md`. التقارير الكاملة في سجل الجلسة، والملخّص في الجدول فوق.
- **الـ 7 Medium، وكلهم بيتصلّحوا في M9.8 (قاعدة الخطورة: Medium يتصلّح أو يتقبل بـ ADR):**
  - **M97A-1:** `Runners.Tokens.go` (`CreateRegistrationToken`) مافيهوش `ConfirmFactor`، والمسار عليه `AllowTokens`. جلسة مسروقة أو PAT بـ `runner.manage` يعمل token ويسجّل runner مزيّف ياخد أسرار الـ jobs اللي بتطابق الـ labels بتاعته. اتأكد في الكود. الإصلاح: العامل الحالي وجلسة متصفح بس، وتحديث `docs/runner/register.md` (فيه مثال `curl`).
  - **M97A-2:** منح admin بدعوة أو تغيير دور أو binding مابيطلبش العامل الحالي ومسموح بـ PAT (العامل مطلوب للـ owner بس). الحساب الجديد بيفضل بعد إلغاء الـ PAT. الإصلاح: العامل الحالي وجلسة متصفح لأي منح admin أو أعلى.
  - **M97C-1:** نفس جذر M94-1، بس بقصد: job يقدر يوصل للسيرفر يبعت 20 طلب `Authenticate` بايظ ويقفل كل الـ runners اللي ورا نفس العنوان لحد 15 دقيقة. الإصلاح: التحقق من MAC التحدي الأول، وحساب الفشل بـ (runner، عنوان). محتاج ADR بيعدّل ADR-0042.
  - **M97C-2:** `driverIsolation` بيعلن `gvisor` لو `DHOW_RUNNER_RUNSC_PATH` متحدد، ومفيش `--runtime` في `createArgs`. اتأكد في الكود. الإصلاح: مايتعلنش، والـ driver يرفض `ISOLATION_GVISOR` لحد ما يتبني.
  - **M97C-3:** مفيش مسح للصور ولا حد حجم. محتاج تصميم (عمر وحجم كلي).
  - **M97F-1:** اسم مشروع Compose الافتراضي هو اسم الهدف، والاسم فريد جوه البيئة بس. هدفين `web` في staging وproduction على نفس الجهاز بيبقوا نفس المشروع. الإصلاح: رفض هدف Compose تاني بنفس (المؤسسة، الجهاز، الـ port، اسم المشروع). محتاج migration من نوع expand وADR.
  - **M97E-1:** `wrapped()` في `Masking/Variants.go` بيطابق السطور عند shift 0 بس. اتأكد بتجربة جانبية. الوثيقة بتقول «كل shift»، فده كمان خطأ في الوثيقة.
- **مداخل جرد الـ fuzz الأربعة (من M9.5):** `Core/Oidc/Github.go` و`Core/Settings/Codec.go` و`apps/runner/internal/Identity` ياخدوا fuzz target صغير، و`Notifications.Config.go` لأ (القيم بتتفحص تاني وقت الإرسال).
- **اللي طلع سليم:** العزل بين المؤسسات في كل الـ modules، وترتيب `Guard`، وسطر `podman create` والتحقق بعده، وseccomp، والـ checkout، و`netguard` (العناوين بكل صيغها وDNS rebinding)، والـ webhook الداخل، وCEL، ومفاتيح الـ host في SSH، وبناء الأوامر البعيدة، والـ envelope وربط القيمة بصفها، وإصلاح M95-1.

### M92-1 لـ M92-12: مراجعة تشغيل النسخ الاحتياطي (M9.2)
- **M92-1:** الـ dry-run كان بيعمل `pg_restore` والترحيل على القاعدة المؤقتة بالاتصال الإداري (اللي معاه `CREATEDB`). النسخة مشفّرة بمفتاح النسخ، فالمسار محتاج صاحب المفتاح أو نسخة مزروعة، بس النتيجة SQL بصلاحيات أعلى من داو نفسه. الإصلاح: الاتصال الإداري بيعمل `CREATE DATABASE ... OWNER <role داو>` و`REVOKE CONNECT ... FROM PUBLIC` و`DROP` بس، والاسترجاع والترحيل بالـ role العادي.
- **غلطة في طلب الإصلاح:** طلبت رفض `host` و`port` في الـ query، وده بيكسر عنوان التنصيب العادي (`?host=<socket>`). اتصحّح: المرفوض `dbname` و`service` و`servicefile` بس، ومعاه `TestDryRunWorksWithTheNativeInstallersAddressShape`.
- **البواقي:** القاعدة المؤقتة اللي مالهاش تاريخ (من نسخة أقدم) مابتتمسحش، وبيتطبع سطر باسمها وأمر الـ `DROP`.

### M98C-1 لـ M98C-6: مراجعة الـ throttle
- الإصلاح الأول عدّ بالزوج (runner، عنوان) ومعاه سقف 10000 صف بعدّ `starts_with`. المراجعة قاست: 4.5 ms على جدول فيه صف واحد، و251 ms على 300 ألف صف، والجدول بيتملى بصف لكل عنوان بيبعت طلب بايظ. يعني الإصلاح فتح طريق تكلفة ماكانش موجود.
- التصميم التاني (اللي دخل): مفتاح `authenticate:runner:<id>` للإثبات الغلط (20 محاولة)، و`authenticate:<ip>` للفشل قبل الإثبات (600)، ومفيش عدّ. عدد الصفوف محدود بعدد الـ runners.
- **مقبول في ADR-0132 من غير سؤال (قرار تقني):** مفيش حد بالعنوان على مسار `Authenticate` في الـ reverse proxy، لأن أي حد بيرفض قبل فحص الإثبات بيرجّع القفل اللي الإصلاح شاله.

### M98A-1 لـ M98A-6: مراجعة الـ step-up
- القاعدة اللي Sabry اختارها: registration token ومنح admin أو أعلى بجلسة متصفح والعامل الحالي بس، والـ API token مايعملش الاتنين.
- المراجعة جرّبت كل مسارات المنح. المسارات الخمسة اللي اتغيّرت سليمة، وفيه مسارين مادخلوش: إعادة إرسال دعوة admin، وإضافة عضو لفريق عليه binding بدور admin. الاتنين بيوصّلوا لنفس نتيجة M97A-2 (حساب admin بيفضل بعد إلغاء الـ PAT).
- الإصلاح: الاتنين ياخدوا نفس `confirmGrant`. قاعدة الفريق مكتوبة ببساطة: أي إضافة لفريق عليه binding بدور admin أو أعلى محتاجة العامل، من غير مقارنة بدور العضو (المقارنة قراءة تانية ممكن تتسابق).

## اللي المراجعة ما غطّتهوش

بيتغطّى في M9.7:
- تشغيل E2E على PostgreSQL حقيقي.
- تفاصيل `installer.ServerChecks` (للمالك بس).
- رسائل `Fix` و`DocsPath` (M7.7).
- محتوى `gen:help` الحالي.
- سلوك الـ proxy مع HTTP/2.
- التزامن في `Core/Outbox/Worker.go`.

## اللي اتأكد إنه سليم (M7)

- **الـ webhooks الخارجة:** رفض userinfo والعناوين الرقمية وغير الـ ASCII، وحل الـ DNS وفحص كل العناوين والاتصال بنفس الـ IP، وإعادة الفحص عند الاتصال (DNS rebinding)، ورفض الـ redirects، وhttps بس، وحجب عناوين metadata والخاصة.
- **القنوات:** Slack وDiscord وTelegram بقايمة سماح للـ host والمسار، والأسرار مختومة وبتظهر مرة واحدة، والـ logs متنضّفة.
- **التوقيع:** HMAC-SHA256 على الوقت والمحتوى، وبيتجدد مع كل محاولة.
- **العزل:** كل استعلامات الإشعارات مقيّدة بالمؤسسة والمشروع، وقناة من نطاق تاني بترجع 404.
- **بث الأحداث:** فحص الصلاحية مع كل إرسال، وشيل العضو بيقفل البث خلال ثانية، والحدود لكل مستخدم ولكل مؤسسة شغّالة.
- **`/system/doctor`:** المستخدم العادي بيشوف النسخة والصحة بس، وتفاصيل الجهاز للمالك.
- **المساعدة:** HTML الخام والروابط الخارجية مرفوضين وقت التوليد ووقت العرض.
- **الواجهة:** الـ CSP صارم، ومفيش `innerHTML` ولا `eval`، وبوابات `Panels.ts` للعرض بس والسيرفر هو الحكم.
