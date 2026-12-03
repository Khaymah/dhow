# جرد الـ fuzz (M9.5)

**التاريخ:** 2026-12-03. **القرار:** [ADR-0123](ADR/0123-fuzz-inventory-and-campaign.md). **الخطة:** [M9-Hardening.md](M9-Hardening.md) §M9.5.

الجدول ده بيحصر كل مدخل بيقبل بيانات من برّه (السيرفر، والـ runner، والـ CLI، والـ plugins، و`internal/`) مقابل الـ `Fuzz*` اللي بيغطيه. المصدر: `make fuzz-list`. قبل الشغل ده كان فيه 60 target (48 للسيرفر والكود المشترك و12 للـ runner)، وبعده 95 (77 للسيرفر والكود المشترك و18 للـ runner).

## الحالة بالأرقام

المدخل هنا يعني parser واحد ليه target واحد أو سبب مكتوب لعدم وجوده. المجموع 106.

| | قبل | بعد |
|---|---|---|
| مداخل ليها target | 60 | 95 |
| مداخل مقبولة من غير target (سبب مكتوب، القسم الرابع) | 0 | 7 |
| مداخل لسه ما اتجردش كودها بعمق (القسم الخامس) | 4 | 4 |
| فجوات من غير قرار | 39 | 4 (هي نفس الأربعة اللي فوق) |
| عدد الـ targets | 60 | 95 |

الأربعة الباقيين مش «من غير تغطية بلا قرار»: القرار إنهم يتجردوا قبل M9.7 (القسم الخامس)، وعشان كده ما اتضافلهمش target من غير ما أقرا كودهم.

## الموجود قبل M9.5

| المدخل | الملف | الـ target | ليه مهم |
|---|---|---|---|
| hash التوكن والـ API token وترويسة `Authorization` | `apps/server/internal/Core/Auth` | `FuzzHashSessionToken` و`FuzzAPITokenHash` و`FuzzAuthorizationHeader` | بوابة الدخول، خطأ هنا تجاوز مصادقة |
| TOTP وrecovery code والإيميل والاسم وطول كلمة السر | `Core/Auth` | `FuzzTotp` و`FuzzRecoveryCode` و`FuzzEmailAndName` و`FuzzPasswordLength` | مدخلات المستخدم المباشرة |
| ردود WebAuthn | `Core/Auth` | `FuzzWebAuthnResponses` | JSON خارجي من المتصفح |
| `Accept-Language` | `Core/I18n` | `FuzzParseAcceptLanguage` | ترويسة بتتقرا في كل request |
| عناوين الـ client والـ proxies الموثوقة | `Core/Middleware` | `FuzzClientIP` | بيحدد الـ rate limit والـ audit |
| شبكات الـ rate limit | `Core/RateLimit` | `FuzzNetwork` | |
| claims الـ OIDC (الإيميل) | `Core/Oidc` | `FuzzEmailVerifiedClaim` و`FuzzAcceptedEmail` | ربط حساب بهوية خارجية |
| الـ webhooks وتوقيعها | `Modules/Sources/Test/Edge` | `FuzzWebhook` | مدخل من الإنترنت من غير جلسة |
| إثبات تعريف الـ pipeline | `Modules/Pipelines/Test/Edge` | `FuzzDefinitionProof` | |
| digest الـ blob | `Core/Blob` | `FuzzParseDigest` | مسار ملف على القرص |
| اسم التنزيل | `Modules/Artifacts/Test/Edge` | `FuzzDownloadName` | ترويسة `Content-Disposition` |
| سلسلة المفاتيح والغلاف المختوم | `Core/Keys` | `FuzzKeyring` و`FuzzOpen` | ملف المفاتيح |
| الـ refs المسموحة ومسار النشر واسم سر المفتاح وتقرير النشر | `Modules/Environments/Test/Edge` | `FuzzAllowedRefs` و`FuzzDeployPath` و`FuzzKeySecretName` و`FuzzDeployReport` | |
| اسم السر | `Modules/Secrets/Test/Edge` | `FuzzSecretName` | |
| ترويسات الـ ingest وأرشيفه | `Modules/Ingest/Test/Edge` | `FuzzIngestHeaders` و`FuzzIngestArchive` | رفع من CI خارجي |
| عنوان الإشعار وعنوان الشات | `Modules/Notifications/Test/Edge` | `FuzzNotifyURL` و`FuzzChatURL` | SSRF |
| `Last-Event-ID` للأحداث وسجل الـ job | `Modules/Events` و`Modules/Jobs` | `FuzzLastEventID` و`FuzzJobLogLastEventID` | |
| الـ refs | `internal/gitref` | `FuzzRef` | بتوصل لأوامر git |
| عنوان الـ clone | `internal/gitsource` | `FuzzCloneUrl` | بتوصل لأوامر git وSSH |
| الـ allowlist وتحضير الـ job spec ونقط الصحة والـ endpoint | `internal/jobspec` | `FuzzAllowlist` و`FuzzPrepare` و`FuzzHealthEndpoints` و`FuzzParseEndpoint` | |
| `.dhow.yml` وCEL والـ matrix | `internal/pipelinespec` | `FuzzParse` و`FuzzCEL` و`FuzzMatrix` | |
| مفتاح الـ cache | `internal/cachekey` | `FuzzRender` | |
| أنماط المسارات | `internal/pathglob` | `FuzzMatchPattern` | |
| فك الأرشيف وتمشيته | `internal/archive` | `FuzzUnpack` و`FuzzWalk` | tar من برّه |
| أمر السيرفر البعيد ومعرّف الإصدار وخطة الدفعات وملف الحالة | `internal/deployrelease` | `FuzzRemoteCommand` و`FuzzReleaseID` و`FuzzRollingPlan` و`FuzzStateFile` | أوامر بتتنفذ على سيرفر العميل |
| سياسة compose | `apps/plugins/deploy-compose/internal/policy` | `FuzzComposePolicy` | |
| الـ masker وbuffering السجل (chunker وspill) | `apps/runner/internal/Masking` و`Logs` | `FuzzMasker` و`FuzzMaskerKeepsCleanText` و`FuzzChunker` و`FuzzSpillRecords` | تسريب الأسرار |
| الـ journal | `apps/runner/internal/Journal` | `FuzzJournalOpen` | |
| الـ grant | `apps/runner/internal/Executor` | `FuzzVerifyGrant` | |
| بروتوكول الـ sandbox | `apps/runner/internal/Sandbox/Wire` | `FuzzDecode` | |
| manifest الـ plugin ومخرجاته | `Executor/Plugin` | `FuzzManifest` و`FuzzOutputs` | |
| الـ egress proxy | `apps/runner/internal/Egress` | `FuzzProxyRequest` و`FuzzExactEndpoints` | |
| سطر التقرير | `Executor` | `FuzzReportLine` | |

## الجديد في M9.5 (35 target)

كل واحد ليه seeds داخل الـ test وخاصية واضحة. أي مدخل كسر قبل كده اتحفظ في `testdata/fuzz` جنب الـ test.

| المدخل | الملف | الـ target | الخاصية |
|---|---|---|---|
| سجل الاكتشاف وإثبات الملف من أوبجكتات git | `internal/gitproof` | `FuzzParseLog` و`FuzzProve` | عدد الأوبجكتات تحت الحد، والإثبات مابينجحش إلا لو أول أوبجكت هو الـ commit بالـ hash اللي اتطلب، وحجم الملف تحت الحد |
| ملف الـ env والـ os-release والـ meminfo والـ answers (المشترك) | `internal/installer` | `FuzzParseEnv` و`FuzzParseOSRelease` و`FuzzParseMemTotal` و`FuzzDecodeAnswers` | ما بيتكتبش سطرين في entry، الـ render ثابت، المقاس مابيتخطاش حد، حد 64 KB، الكتابة والقراية بترجعوا نفس القيم |
| النطاقات المسموحة وسياسة العناوين (SSRF) | `internal/netguard` | `FuzzParseCIDRs` و`FuzzPolicyDenial` | مفيش نطاق مقبول بيتقاطع مع النطاقات الممنوعة دايمًا، وعناوين الـ metadata والـ loopback والـ link-local (حتى جوه NAT64 و6to4) بتتمنع دايمًا |
| اسم المضيف | `internal/hostname` | `FuzzCheck` | مفيش IP ولا رقم ولا حروف كبيرة ولا مسافة اتقبلت، والـ labels تحت الحد |
| عنوان السيرفر والـ provenance والتوكن في الـ CLI | `internal/ingestpush` | `FuzzEndpoint` و`FuzzProvenanceJSON` و`FuzzValidToken` | https أو http على الجهاز نفسه بس، ولا بيانات دخول، والـ host بعد الكتابة والقراية هو هو، والـ provenance بيرجع زي ما دخل وتحت الحد |
| المفتاح العام للسيرفر الملصوق | `internal/sshhostkey` | `FuzzParse` | الشكل الأساسي ثابت، وبصمته بتساوي بصمة المفتاح |
| رسائل التوقيع بين الـ runner والسيرفر ومفاتيحه | `internal/runnersig` | `FuzzMessagesAreUnambiguous` و`FuzzParseKeys` | مدخلين مختلفين مابيطلعوش نفس الرسالة الموقّعة أبدًا، وأنواع الرسائل مابتتشابهش |
| `.env` للـ runner والإعدادات | `apps/runner/internal/Config` | `FuzzParseServerURL` و`FuzzParseSize` و`FuzzLoad` | https بس برّه التطوير، حدود الـ CPU والذاكرة والـ pids داخل حدود الجهاز، مفيش سعة برّه المدى |
| ملف إجابات الـ runner | `apps/runner/internal/Installer` | `FuzzParseAnswers` | مفيش قيمة env فيها سطر جديد أو اقتباس، والـ token file مابيتكتبش |
| خطة الـ checkout | `apps/runner/internal/Agent/Checkout` | `FuzzParsePlan` | العنوان بيرجع زي ما دخل، مفيش قيمة بتبدأ بـ `-`، والعمق داخل الحد |
| أسماء ملفات الأسرار | `apps/runner/internal/Agent` | `FuzzSecretFileNames` | مفيش ملف اتكتب برّه مجلد الأسرار، والصلاحية `0400`، وبعد المسح مفيش حاجة باقية |
| الإعدادات (SMTP والحدود) | `apps/server/internal/Config/Settings` | `FuzzParseSettings` | الحدود محترمة، مفيش سطر جديد أو NUL في أي حقل بريد، ومفيش مرحّل على عنوان الـ metadata، ومفيش كلمة سر على اتصال مش مشفّر |
| توكنات الـ runner | `Core/RunnerAuth` | `FuzzRunnerTokens` | شكل واحد بس لكل توكن، والتسجيل مش بيتقبل كوصول |
| ETag و`If-None-Match` | `Core/Response` | `FuzzETagMatches` و`FuzzETagOf` | مفيش تطابق من غير جزء بيساويه فعلًا، والـ tag بيطابق نفسه |
| ملف إجابات التنصيب | `Core/Installer` | `FuzzParseAnswers` | الدومين آمن للـ proxy، مفيش سطر جديد في أي حقل، والكتابة ثابتة |
| بناء رسالة البريد | `Core/Mail` | `FuzzBuildMessage` | مفيش ترويسة زيادة، مستلم واحد، الموضوع بيرجع زي ما هو، والجسم مابيضيعش |
| مفتاح age العام | `Core/Keys` | `FuzzParseRecipient` | المفتاح الخاص مابيتقبلش أبدًا |
| payload الإشعار وتوقيع الـ webhook الصادر | `Modules/Notifications/Test/Edge` | `FuzzNotificationPayload` و`FuzzNotificationSignature` | مفيش حرف تحكم، الحقول تحت 120 حرف، الـ encode ثابت، والتوقيع مابيتقبلش برّه نافذة الـ replay أو لـ body تاني أو لسر تاني |
| بيئة خطوة النشر | `internal/jobspec` | `FuzzParseTargetStep` | المسار مطلق ومن غير `..`، والمستخدم مابيتقراش كخيار لـ ssh، ومعرّف الإصدار اسم واحد، والـ hooks سطر واحد |
| نموذج compose بعد الحل | `apps/plugins/deploy-compose/internal/resolved` | `FuzzResolvedCheck` | اللي بيتقبل: نفس المشروع، نفس الصور المثبّتة، من غير build، والـ binds جوه الإصدار وللقراية بس |
| إخفاء عنوان الـ IP ووصف المتصفح في تنبيه الأمان | `Core/Alert` | `FuzzApproximateIP` و`FuzzAlertMessage` | النطاق مقنّع وبيحتوي العنوان، مفيش سطر جديد في الموضوع، والأسماء من قايمة معروفة |
| رد فحص كلمات السر المسرّبة | `Core/Auth` | `FuzzMatchRange` | مفيش كلمة سر اتحسبت مسرّبة من غير سطر بيقول كده |

## مقبول من غير target (سبب مكتوب)

| المدخل | ليه مقبول |
|---|---|
| طلبات الـ API (JSON bodies) | بتتفك بـ `encoding/json` من كود `oapi-codegen` المتولّد، والتحقق بعدها في قواعد الحقول اللي ليها targets (اسم، إيميل، سر، مسار). مفيش parser مكتوب بإيدينا |
| رسائل Connect/gRPC لبروتوكول الـ runner | `protobuf` متولّد من `packages/proto`، والـ payloads اللي جواها بتتفحص في `FuzzVerifyGrant` و`FuzzPrepare` و`FuzzParseTargetStep` |
| أعلام الـ CLI | مكتبة `flag` القياسية، والقيم اللي بتوصل للشبكة بتعدّي على `FuzzEndpoint` و`FuzzProvenanceJSON` و`FuzzValidToken` |
| `.dhow.yml` في `dhow lint` | بيستدعي `internal/pipelinespec`، وفيه `FuzzParse` |
| ناتج أوامر النظام في `Doctor` (`systemctl` و`dpkg`...) | ناتج أوامر على نفس الجهاز بصلاحية الـ root اللي بيشغّل الـ installer، مش مدخل من برّه |
| أدوات التطوير (`internal/leaksweep` و`deploy/*`) | مش في المسار الإنتاجي، ومدخلها ملفات الـ CI نفسه |
| نسخ `internal/backup` | ملك agent تاني، وعنده `FuzzBackupReader` |

## لسه ما اتجردش بعمق

الأربعة دول ما قريتش كودهم كله، فمش محسوبين فوق. لو واحد فيهم بيفك JSON أو نص من برّه، يتضاف له target قبل M9.7.

| المنطقة | الشبهة |
|---|---|
| ردود مزوّد GitHub الـ OAuth (`Core/Oidc/Github.go`) | بيفك JSON من خدمة خارجية (الإيميلات والمستخدم) |
| ترميز الإعدادات (`Core/Settings/Codec.go`) | تحويل بين نص ومفتاح JSON |
| إعدادات القنوات (`Modules/Notifications/Notifications.Config.go`) | JSON من المستخدم لكل نوع قناة |
| ملف هوية الـ runner (`apps/runner/internal/Identity`) | ملف على القرص، بس صلاحياته مقفولة |

## مشاكل ظهرت من الـ fuzz

| # | المكان | المشكلة | الحالة |
|---|---|---|---|
| 1 | `Config/Settings` (`checkSMTPHost`) | مضيف SMTP فيه NUL أو حرف تحكم كان بيتقبل، و`169.254.169.254\x00` كان بيعدّي فحص عنوان الـ metadata لأنه مابقاش بيتقرا كعنوان. مش قابل للاستغلال لأن Go بيرفض الاسم عند الاتصال، والإعداد بيغيّره admin بس | اتصلّح (commit منفصل، حرف التحكم مرفوض) |
| 2 | `apps/runner/internal/Config` (`ParseServerURL` و`loadOrigin`) | `https://:443` كان بيعدّي (فيه port من غير host) والـ origin بيطلع `https://` | اتصلّح (commit منفصل) |
| 3 | `internal/installer` (`ParseEnv` ثم `RenderEnv`) | قيمة جوه علامات اقتباس (`A="q"` أو `A="\"q\""`) بتتفك، لكن `RenderEnv` بيكتبها من غير اقتباس، فالقيمة اللي كانت بتبدأ وتنتهي بـ `"` بتتغيّر في أول إعادة كتابة لـ `runner.env` (والـ `.env` بتاع السيرفر). مش بيتصلّح هنا لأنه بيغيّر شكل ملف بيقراه systemd | مفتوح. الـ fuzz مقيّد حاليًا بقيم من غير اقتباس. الاقتراح: `RenderEnv` يلفّ بـ `"` ويهرّب `"` و`\` في أي قيمة فيها اقتباس أو مسافة |
| 4 | `deploy-compose/internal/resolved` (`checkSecurity` و`checkTop`) | الفاحص التاني بعد `docker compose config` مابيرفضش `userns_mode: host` ولا `cgroup: host` ولا `runtime` ولا `sysctls` ولا `cgroup_parent` ولا `group_add` ولا `secrets`/`configs` على ملف من السيرفر، مع إن فاحص المصدر (`policy`) بيرفضهم بكودات `USERNS_HOST` و`CGROUP_HOST` و`RUNTIME` و`SYSCTLS` و`SECRET_SOURCE`. الفاحص التاني موجود بالظبط لحالة اختلاف قراءة بين الفاحصين (ADR-0096)، فالفجوة بتخلّي طبقة الدفاع التانية أضعف من الأولى | مفتوح، لمسار أمني وسلوك بيعتمد عليه المستخدمين. الاقتراح: نفس مفاتيح `policy/always.go` السطور 14 و19-20 تتفحص في `checkSecurity` لما `AllowUnsafe` مقفول، و`checkTop` يرفض `file` في `secrets`/`configs` برّه مجلد الإصدار |
| 5 | `Core/Mail` (`build`) | جسم رسالة فيه `\r\n` بيطلع بسطر فاضي زيادة (`\r\r\n` ثم normalization)، ونص فيه `\r` لوحده بيتحول لسطر جديد. مش ثغرة، المحتوى كله بيوصل | مقبول. الـ fuzz بيقارن المحتوى من غير فواصل الأسطر |
| 6 | `internal/ingestpush` (`Endpoint`) | `https://host:99999` بيتقبل (port برّه المدى)، والفشل بيحصل وقت الاتصال | مقبول، فشل مبكر كفاية |

## الحملة الطويلة (60 دقيقة لكل target)

قرار Sabry (سؤال 6، ب): مرة واحدة، كـ job يدوي على GitHub، والليلي يفضل 30 دقيقة.

1. افتح Actions ← **Fuzz nightly** ← **Run workflow**.
2. اختار الـ branch (`main` بعد الدمج، أو branch الـ M9.5 قبله).
3. في `fuzztime` اختار `60m` (الخيارات: `30m` الافتراضي و`60m` و`10m` و`1m`).
4. أو من الطرفية: `gh workflow run fuzz-nightly.yml --ref main -f fuzztime=60m`.
5. الـ workflow بياخد القايمة من `make fuzz-list` (95 target)، فكل target جديد داخل تلقائي. الحد الزمني للـ job 80 دقيقة لـ `60m` بس، و50 للباقي.
6. المطلوب في ملاحظة الـ PR: عدد الـ execs في سجل كل target، وعدد الـ crashers. الـ crasher بيتحفظ كـ artifact اسمه `sensitive-fuzz-crashers-<target>` لمدة 7 أيام.

ملاحظات:
- الـ workflow ليه `concurrency: fuzz-nightly` من غير إلغاء، فلو الليلي شغّال، الحملة بتستنى وراه.
- التكلفة تقريبًا 95 ساعة runner (ببلاش لأن الريبو public).
- `FuzzParseKeys` بطيء جدًا (حوالي 2700 exec في الدقيقة لأن تحميل مفتاح ML-KEM تقيل)، فـ 60 دقيقة له مش هتغطي أكتر من 160 ألف مدخل. ده كافي لأن الدالة قصيرة.
- `FuzzLoad` و`FuzzSecretFileNames` بيعملوا I/O على القرص، فبطاء نسبيًا (90 ألف و34 ألف exec في الدقيقة).
- لا تشغّل الحملة على جهاز Sabry المحلي مع جلسات تانية شغّالة (الـ fuzz بياخد كل الـ CPUs).

## خاصية الـ targets الجديدة، ومقارنة بالمعايير

- `make fuzz-list` بيطبع 95، و`make fuzz` وبقية الـ targets بتشتغل على نفس القايمة.
- كل target جديد اتشغّل 60 ثانية على الأقل في الشغل ده ونجح (باستثناء الـ crashers اللي فوق، واتصلّحت أو اتضبطت الخاصية).
