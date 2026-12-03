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
| M94-1 | دخول الـ runners: الحد لكل عنوان بيرفض runners سليمة لما تبدأ مع بعض | Low | مفتوح، في M9.8 | — | — |
| M94-2 | حد `Lease` لكل runner أشد من المكتوب في ADR-0042 | Info | مفتوح، يتراجع في M9.8 | — | — |
| M94-3 | الـ outbox: قاطع الدايرة بيحوّل الباقي لـ `dead` | Info | سلوك مقصود، يتوثّق | — | — |
| M95-1 | النشر بـ Compose: فحص الملف بعد الحل ناقص مفاتيح | Medium | اتقفل | #173 | `TestWhateverTheParserMissedFailsClosedAfterInterpolation` و`TestRealComposeOutputOfAcceptedFilesPassesAndOfDangerousFilesDoesNot` في `apps/plugins/deploy-compose/internal/resolved/resolved_test.go` |
| M95-2 | إعدادات البريد: الـ host بيقبل NUL وحروف تحكم | Low | اتقفل | #173 | `TestTheSMTPHostRefusesControlCharacters` في `apps/server/internal/Config/Settings/Mail_test.go` |
| M95-3 | الـ runner: عنوان سيرفر فيه port من غير host بيتقبل | Low | اتقفل | #173 | `TestAServerAddressWithoutAHostIsRefused` في `apps/runner/internal/Config/ServerUrl_test.go` |
| M95-4 | الـ runner: `RenderEnv` بيكتب القيمة من غير علامات التنصيص | Low | اتقفل | #173 | `TestRenderEnvQuotesWhatTheBareFormWouldChange` و`FuzzRenderEnvRoundTrip` في `internal/installer`، و`TestParseEnvFileReadsWhatTheInstallerWrites` في `apps/runner/internal/Config/Owner_test.go` |
| M91-1 | النسخ الاحتياطي: فشل بعد مسح القاعدة مابيتقالش عليه | Medium | اتقفل | #173 | `TestRestoreThatFailsAfterTheWipeSaysTheDatabaseIsEmpty` و`TestRestoreChecksTheDumpIsReadableBeforeItWipesAnything` في `apps/server/cmd/dhow-server/backup_hardening_test.go` |
| M91-2 | النسخ الاحتياطي: نسخة من غير جزء القاعدة أو الإعدادات بتتقبل | Medium | اتقفل | #173 | `TestABackupWithoutADatabasePartIsRefusedEverywhere` في نفس الملف |
| M91-3 | النسخ الاحتياطي: الاسترجاع بيكتب في مسار من الـ manifest | Medium | اتقفل (قايمة سماح بعد ما قايمة المنع طلعت ناقصة) | #173 | `TestAForgedConfigRootCannotAimTheRestoreAtASystemPath` و`TestInPlaceAcceptsOnlyTheConfigDirectoryAndTheRootsTheOperatorNames` و`TestInPlaceRefusesASymbolicLinkInAnAncestor` في نفس الملف |
| M91-4 | النسخ الاحتياطي: كتابة الإعدادات مابتتفحصش قبل مسح القاعدة، والفشل بعدها برسالة عامة | Low | اتقفل | #173 | `TestPlanningStopsOnWhatCannotBeWrittenBeforeTheDatabaseIsTouched` و`TestAConfigWriteThatFailsAfterTheDatabaseIsRestoredIsReportedWithThePaths` |
| M91-5 | النسخ الاحتياطي: خطأ `pg_restore` ممكن يشيل قيمة صف | Low | اتقفل | #173 | `TestToolErrorsNeverCarryRowData` |
| M91-6 | النسخ الاحتياطي: رمز الخروج 92 («مفيش حاجة اتغيّرت») بعد ما القاعدة اترجّعت | Low | اتقفل | #173 | `TestABaseSwappedForALinkAfterPlanningIsNotFollowed` و`TestAnAllowedRootSwappedForALinkWhileTheDatabaseRestoresIsNotFollowed` (بيتأكدوا من الرمز 95) |
| M91-7 | النسخ الاحتياطي: مجلد الشغل مابيتفحصش بعد ما يتعمل | Low (Medium لو المشغّل اختار مجلد حد تاني يكتب فيه) | اتقفل جزء (الفحص بعد الإنشاء)، والباقي في M9.8 | #173 | `TestAWorkDirectoryThatAppearsBetweenTheCheckAndItsUseIsCheckedAgain` و`TestARestoreWorkDirectoryMustBePrivate` |
| M91-8 | النسخ الاحتياطي: الملف المؤقت وقت الكتابة باسم متوقَّع من غير `O_EXCL` | Low | اتقفل | #173 | `TestRestoreNeverWritesOverExistingConfigFilesWithoutForceAndConfirmation` (مفيش ملف مؤقت بيفضل) |
| M91-9 | النسخ الاحتياطي: نافذة بين فحص مجلدات الوجهة والكتابة تحت `--in-place-root` | Low | اتقفل جزء (الفحص بيتعاد قبل الكتابة)، والمشي بـ `openat` في M9.8 | #173 | `TestAnAllowedRootSwappedForALinkWhileTheDatabaseRestoresIsNotFollowed` |
| M91-10 | النسخ الاحتياطي: `backup create` مابيفحصش مجلد `--out` بقاعدة مجلد الشغل | Low | مفتوح، في M9.8 | — | — |

## المراجعات

| المراجعة | التاريخ | النطاق | النتيجة |
|---|---|---|---|
| M7 (بند 2 في M9.6) | 2026-12-03 | الإشعارات، وبث الأحداث، و`/about` و`/system/doctor`، والمساعدة، والواجهة (CSP وTrusted Types)، والعزل بين المؤسسات في مسارات M7 | مفيش Critical ولا High ولا Medium. 3 Low |
| M11.2 (نافذة البروتوكول) | 2026-12-03 | بوابة دخول الـ runner في السيرفر، وعميل الـ runner، وADR-0126 | مفيش تجاوز للدخول ولا تشغيل مكرر. 3 Low وواحد Info، واتصلّحوا قبل الدمج |
| M9.5 (جرد الـ fuzz، مش مراجعة) | 2026-12-03 | 106 مدخل بيقبل بيانات من برّه، و35 target جديد، كل واحد 60 ثانية | Medium واحد اتقفل، واتنين Low اتقفلوا، وواحد Low مفتوح |
| M9.1 (النسخ الاحتياطي، 3 مراجعات) | 2026-12-03 | `internal/backup` وأوامر `dhow-server backup`، وADR-0121. المراجع مستقل وبيقرا بس، وكل جولة إصلاح اتراجعت تاني | مفيش Critical ولا High. 3 Medium اتقفلوا (واحد منهم احتاج جولتين)، و7 Low: 4 اتقفلوا، واتنين اتقفل جزء منهم، وواحد مفتوح |
| M9.4 (اختبارات الحمل، مش مراجعة) | 2026-12-03 | سبع سيناريوهات بحجم `small` على جهاز التطوير | مفيش خطأ صحة. 3 ملاحظات من الأرقام (M94-1 لـ M94-3) |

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

### M91-1 لـ M91-10: مراجعات النسخ الاحتياطي
- **الجولة 1 (F1 لـ F11):** 3 Medium. (F1) لو `pg_restore` فشل بعد المسح، الرسالة ماكانتش بتقول إن القاعدة فاضية. (F2) نسخة من غير `database.pgdump` كانت بتعدّي `verify`. (F3) `restore` كان بيكتب ملفات الإعدادات في أي مسار مكتوب في الـ manifest. الـ 3 اتصلّحوا، ومعاهم 5 Low و3 Info (مفاتيح بصيغ مش دقيقة، وقطع chunk كامل، وكلمة السر في الـ argv، ومجلد التجهيز جنب الملف).
- **الجولة 2 (N1 لـ N6):** إصلاح F3 كان قايمة منع وطلعت ناقصة (`/root/.bashrc`، و`/home/<user>/.ssh`، و`/var/run`). اتبدّلت بقايمة سماح: `/etc/dhow` و`--in-place-root`. واتصلّح: الفحص قبل المسح (N2)، وإعادة فحص المجلد قبل `OpenRoot` (N3)، ونص `pg_restore` (N5)، وملف binary بـ 52 MB اتعمله commit بالغلط (N6، ومادخلش الـ branch).
- **الجولة 3:** قايمة السماح سليمة (`/etc/dhow2` و`/etc/dhow/../x` و`/` و`/etc` بيترفضوا). 4 Low جداد (M91-6 لـ M91-9) اتصلّحوا في الجلسة الرئيسية، و`--in-place-root` بقى لازم مسار مطلق.
- **اللي فاضل في M9.8:** `os.Root` على مجلد التجهيز (M91-7)، والمشي بـ `openat(O_NOFOLLOW)` على مجلدات الوجهة (M91-9)، وفحص مجلد `--out` في `create` (M91-10). الافتراضيات (`/etc/dhow` و`/var/lib/dhow-update/backups`) سليمة في التلاتة.
- **ملاحظة لـ M9.2:** الملفات المسترجعة ملك اللي شغّل الأمر. في Compose ملف سلسلة المفاتيح لازم يبقى ملك مستخدم الحاوية، فتمرين الاسترجاع (M9.3) لازم يشغّل `doctor` بعد الاسترجاع ويتأكد من أمر الـ `chown`، أو `restore` يحافظ على الـ uid والـ gid لما يشتغل كـ root.
- **مقبول ومكتوب في ADR-0121:** صاحب مفتاح النسخ يقدر يشغّل SQL بصلاحيات مستخدم القاعدة، و`--in-place-root` بيقبل أي مجلد بعمق 2، وسطور `pg_dump` بتتطبع بحد 300 حرف.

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
