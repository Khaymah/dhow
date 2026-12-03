# خطة M10: النسخة التجريبية العامة (Public Beta)

**الحالة:** مقبولة. Sabry جاوب يوم 2026-12-03 (القسم «إجابات Sabry» تحت).

## الهدف
شرط خلاص M10 في `docs/roadmap.md` (الصف M10، بعد [ADR-0068](ADR/0068-first-production-release-scope.md)): **أول فرق خارجية بتشغّل داو في الإنتاج.** ده معناه:
- **طريقتين تنصيب متحصّنتين:** حزمة Compose، والـ binary بالـ installer التفاعلي، وكل واحدة بتتجرّب على جهاز نضيف قبل أول tag.
- **موقع وثائق** بالعربي والإنجليزي (ar/en).
- **أداة نقل من Deploy Center v3** ([ADR-0002](ADR/0002-rewrite-with-v3-hotfix.md) و[ADR-0071](ADR/0071-deploy-center-importer-never-copies-secrets.md): بتنقل الأسماء وماتنقلش ولا قيمة سر).
- **قنوات مجتمع** وملاحظات إصدار بالعربي والإنجليزي.
- **فحص تحديثات** من feed موقّع (TUF) يتقفل في الشبكات المعزولة، و**تحديث بزرار** بنسخة احتياطية قبله ورجوع أوتوماتيك لو فحص الصحة فشل.
- **قواعد التوافق** للإعدادات و`/api/v1` و`.dhow.yml`.

المراجع:
- [`Upgrades-and-Help.md`](Upgrades-and-Help.md) و[ADR-0077](ADR/0077-upgrades-migrations-and-update-policy.md): المراحل U3 وU7 وU8 وU9 وU12 هي أغلب M10، وده المصدر الوحيد لتفاصيلها (الـ feed والـ ceremony والـ updater والرجوع). الخطة دي بتوزّعها على PRs وما بتكرّرش تفاصيلها.
- [ADR-0024](ADR/0024-install-methods.md) و[ADR-0036](ADR/0036-interactive-host-installer.md) و[ADR-0060](ADR/0060-host-size-check.md) (التنصيب)، و[ADR-0064](ADR/0064-arabic-first-documentation.md) (الوثائق)، و[ADR-0113](ADR/0113-in-app-help-faq-and-whats-new.md) (المساعدة و«الجديد»)، و[ADR-0119](ADR/0119-ci-runs-on-main-only.md) (الـ CI على `main` بس وتشغيل يدوي).
- [`M9-Hardening.md`](M9-Hardening.md) و[`M11-GA.md`](M11-GA.md): مسودتين اتكتبوا بالتوازي مع الخطة دي (قريت منهم سطور التوزيع بس). **الخلاف اللي كان بين الخطتين اتحل يوم 2026-12-03:** U3 بقى PR واحد هنا (M10.1)، و`M11-GA.md` بتشاور عليه. وM9 (سؤال 4 فيها) بتقترح إن مفتاح النسخ الاحتياطي و`dhow-backup.timer` والحد في M9، وقواعد «آخر 3 نسخ قبل الترقية» في M10 (بتتعمل في M10.5أ).
- شرط Sabry الملزم من ADR-0077: **كله ببلاش** (مفيش دومين ولا خدمة مدفوعة ولا hardware key).

**قبلها:**
- **M9 (التحصين)** لسه ما بدأتش (`docs/roadmap.md`، ومفيش `Plan/M9-*.md`). M10 معتمدة عليها في حاجتين: **U5** (`dhow-server backup`) اللي التحديث بزرار محتاجه، و**شرط ما بيتأجّلش** من ADR-0068: مفيش إعلان عام قبل ما المراجعة الخارجية واختبار الاختراق يقفلوا بلا Critical أو High. يعني شغل M10 يبدأ قبل M9، بس **إعلان البيتا وأول tag لفرق بره** مايتعملوش قبلها.
- M7 خلصت (#155)، وM6 خلصت ما عدا تشغيل الـ demo على Debian 13 نضيف.

## مش في M10
- **Kubernetes وHelm** ([ADR-0048](ADR/0048-runner-packaging-and-kubernetes.md) وADR-0068): بعد أول نسخة. على Kubernetes الفحص بيشتغل والتحديث إشعار بس.
- **التثبيت الأوتوماتيك** (سياسة «الأمني أوتوماتيك» والنافذة والـ quiesce، U10)، و**محدّث Compose** على الـ host، و**تحديث الـ runner لنفسه** ونافذة بروتوكوله N وN-1 (U11): كلهم M11 ([`Upgrades-and-Help.md`](Upgrades-and-Help.md) U10 وU11). في M10 زرار «حدّث الآن» للـ binary بس، وCompose بيعرض أوامر الترقية بالـ digest بالظبط (إشعار بس، قرار 4 في ADR-0077).
- **الحزمة الموقّعة للشبكات المعزولة** (`ee/`، M8): المعزول في M10 = الفحص مقفول والترقية بـ `get.sh` من ملفات متنقولة.
- **SELinux** وgVisor وBitbucket وStatic/CDN/SFTP والمحرر المرئي وTeams وWhatsApp وM8 (ADR-0068).
- **telemetry**، ولا حتى اختيارية. **بحث في موقع الوثائق** (البحث موجود في `/help` جوه التطبيق).
- **M4.5 وM4.6** (GitHub App وGitLab): لسه مستنيين حسابات الاختبار ([`Status.md`](Status.md)). فرق البيتا اللي على GitHub أو GitLab بتشتغل بـ Git عام (deploy key وwebhook) لحد ما يتقفلوا (انظر المخاطر).

## اللي موجود النهارده (اتراجع في الكود يوم 2026-12-03)
| المجال | الموجود | المكان |
|---|---|---|
| التنصيب بالـ binary | `get.sh` (checksum دايمًا، وcosign لو موجود، و`--component server\|runner\|cli`، والنسخة من `releases/latest`) | `deploy/install/get.sh` |
| الـ installer | engine مشترك، و`install` و`doctor` و`uninstall`، والأسئلة وملف الإجابات | `apps/server/internal/Core/Installer/*` و`internal/installer` |
| Compose | `compose.yaml` بـ Postgres 18 مثبّت بالـ digest وصورة داو بـ tag (`${DHOW_IMAGE:-ghcr.io/khaymah/dhow:latest}`، سطر 61)، و`init.sh` | `deploy/compose/` |
| systemd | `dhow.service` و`dhow-runner.service` و`smoke-install.sh` | `deploy/systemd/` |
| الإصدار | `release.yml` (696 سطر) على tag `v*`: الصور وcosign keyless وأرشيفات reproducible وSBOM وprovenance و`SHA256SUMS` موقّع و`verify-install` وmirror لـ `Khaymah/dhow-action`. **من غير** حزمة Compose كـ asset (`deploy/release/dist.sh` مافيهوش compose) | `.github/workflows/release.yml` و`deploy/release/dist.sh` |
| الـ CI للتنصيب | `installer.yml` (4 توزيعات، وFedora على 44)، و`vm-test.yml` (تنصيب الـ **runner** على Debian 13 بـ QEMU) | `.github/workflows/` |
| الوثائق | `docs/install/` (10 ملفات منها `upgrades.md` للـ schema وrollback)، و`docs/guides/` (17)، و`docs/releases/0.1.0.md` بعنوان واحد، والنسخة الإنجليزي بنفس المسارات، و`make docs-check` | `docs/` و`docs/en/` |
| موقع وثائق | **مفيش.** الروابط في التطبيق بتروح لـ GitHub blob (`DOCS_BASE_URL`)، وADR-0064 رفض أداة بناء للوثائق وقتها. مفيش `mkdocs` ولا `vitepress` ولا `docusaurus` في الريبو | `apps/web/Src/Core/Help/DocsUrl.ts` |
| المساعدة | `/help` وFAQ و«الجديد» من `docs/releases/` بـ `pnpm gen:help`، و«عن داو» و`GET /system/doctor` | `apps/web/Src/Core/Help/` و`Modules/System` |
| الترقية | `migrate status\|plan\|dry-run`، و`SchemaFloor`، والرمز `78`، و`Core/Backfill` | `apps/server/internal/App/Migrate.go` و`docs/install/upgrades.md` |
| `.dhow.yml` | `version: 1` إجباري، وغيره `VERSION_UNSUPPORTED` | `internal/pipelinespec/codes.go` |
| الـ importer | **مفيش كود.** ADR-0071 بس. ومفيش في الريبو أي إشارة لشكل تصدير Deploy Center v3 (غير مراجعة) | — |
| النسخ الاحتياطي | أوامر `pg_dump` يدوي في الوثائق بس. مفيش `dhow-server backup` (U5) | `docs/install/compose.md` سطر 109 |
| الـ feed والـ updater | **مفيش**: لا `internal/updatefeed` ولا `internal/updater` ولا `dhow-feed` ولا `pages.yml` ولا `deploy/upgrade-test` | — |
| `/meta` العام | لسه بيرجّع `Version` و`Commit` (مطلوبين في schema `Meta`، `openapi.yaml` سطر 6861)، مع إن قرار 8 في ADR-0077 قال يتشالوا | `packages/openapi/openapi.yaml` |
| قنوات المجتمع | `CONTRIBUTING.md` و`SECURITY.md`، ومفيش `.github/ISSUE_TEMPLATE` ولا Discussions ولا `CODE_OF_CONDUCT` | `.github/` |

## مراحل U: اللي اتعمل واللي في M10 واللي في M11
مصدر الحالة: [`Status.md`](Status.md) (فقرة «الترقيات والمساعدة») وفحص الريبو النهارده.

| المرحلة | الحالة | فين |
|---|---|---|
| U1 hook الـ migrations | اتعمل (#85) | — |
| U2 توافق الـ schema في الـ binary | اتعمل (#90) | — |
| U3 اختبار الترقية في CI | **اتعمل يوم 2026-12-03** ([ADR-0125](ADR/0125-upgrade-test-in-ci.md)): `make upgrade-test` و`make upgrade-test-negative` وjob `upgrade` في `ci.yml`. فاضل: أول تشغيل أخضر على `main`، والتشغيل الليلي، ومقارنة آخر tag (في M10.2) | **M10.1** |
| U4 الـ backfills | اتعمل مع M5.2 (#92) | — |
| U5 النسخ الاحتياطي والاسترجاع | **لسه**، وهو في **M9** (تمرين الاسترجاع بيستخدمه) | M9، وM10.5 معتمد عليه |
| U6 المساعدة جوه التطبيق | اتعمل في M7 (#129 `Fix`/`DocsPath`، #134 «عن داو» وdoctor، #135 المساعدة وFAQ و«الجديد»). **فاضل منه:** شيل `Version` و`Commit` من `/meta` العام، ومصدر كل إعداد وعمر النسخة الاحتياطية وفحوص الـ host في doctor | M10.8 وM10.9 |
| U7 هندسة الـ releases والـ feed | **لسه** | **M10.2 وM10.3** |
| U8 فحص التحديثات والسياسة والإشعارات | **لسه** | **M10.3 (الـ client) وM10.4** |
| U9 الـ updater والرجوع | **لسه** (الـ binary بس في M10) | **M10.5أ وM10.5ب** |
| U10 الأوتوماتيك والنافذة وCompose | لسه | **M11** |
| U11 الـ runner N-1 وتحديثه لنفسه | لسه | **M11** |
| U12 عقود التوافق | **لسه** (مفيش `Config/Deprecations.go`) | **M10.8** |

## ترتيب الشغل
```
M10.1 upgrade-test ──► M10.2 release eng ──► M10.3 feed + client + Pages ──┬─► M10.4 update check ──┐
                                                                            └─► M10.5أ updater engine ─┼─► M10.5ب units + button + VM e2e ─► M10.9 ─► M10.10
M10.6 docs site (pages.yml)  ·  M10.7 importer  ·  M10.8 compat contracts          (مستقلين، بيبدأوا مع M10.1)        U5 من M9 ──┘
```
- **بيبدأوا في نفس اليوم (4 agents):** M10.1 وM10.6 وM10.7 وM10.8.
- **بعد M10.3 (2 agents):** M10.4 وM10.5أ. التحديث بزرار (M10.5ب) محتاج الاتنين **وU5 من M9**.
- **قائمة ملكية الملفات** (عشان مايتعاركوش) في [التوازي](#التوازي).

## تقسيم الـ PRs
كل PR واحد بيعدّي `make check` ومراجعة أمنية مستقلة وإصلاح الـ Critical والـ High قبل الدمج ([ADR-0119](ADR/0119-ci-runs-on-main-only.md))، وفيه اختبارات سلبية لكل مسار أمني، وADR بقراراته في أوله، وبيتفتح draft PR من أول commit، والوثائق بالنسختين في نفس الـ commit. المراحل اللي بتلمس الـ feed أو الـ updater أو النسخ الاحتياطية (M10.3 وM10.4 وM10.5أ وM10.5ب) **المراجعة الأمنية المستقلة إجبارية** (`Upgrades-and-Help.md`، قسم المراحل). والـ CI على `main` بس، فكل «قبول» فيه تشغيل `workflow_dispatch` على الـ branch لو التغيير في workflow أو في حاجة محتاجة الـ jobs الثقيلة.

### M10.1: اختبار الترقية في الـ CI (U3)
- **الحجم:** M. **الاعتماد:** U2 (خلص). **توازي:** نعم. **مش معتمد على M9، وبيبدأ في أول موجة تنفيذ** لأن بوابة `release.yml` في M10.2 معتمدة عليه.
- **اللي بيتغيّر عن U3 بسبب ADR-0119:** الـ CI على `main` بس، فالـ base لحد أول tag هو الـ commit اللي قبل الدمج على `main` (`HEAD^1`)، وبعد أول tag هو آخر tag. بيتكتب في ADR.
- **المحتوى:**
  - `deploy/upgrade-test/run.sh` و`make upgrade-test`: بيبني binary الـ base وبيبني الـ head على PostgreSQL 18. الـ base هو `HEAD^1` على `main` (الدمج squash، فده تغيير الـ PR) أو merge-base مع `main` في التشغيل اليدوي، وبعد أول tag بيبقى آخر tag وكمان اللي قبله (التشغيل قبل release بس). لحد ما فيه tag، مفيش مقارنة بـ tag وده مكتوب في الـ ADR.
  - الخطوات: (1) base بيقوم ويتعمل seed بالـ API (owner ومؤسسة ومشروع وrunner وjob بـ logs وسر وبيئة وهدف نشر)، (2) head بيقوم ويطبّق الـ migrations وكل اللي اتعمل ظاهر وأسراره بتتفك، (3) base تاني على الـ schema الجديد: ready وsmoke، إلا لو الـ floor اترفع فيقف بالرمز `78`، (4) `pg_dump` عادي واسترجاعه في قاعدة تانية وbase بيقوم عليه (والسلسلة على القرص لأن U5 مش موجود).
  - job `upgrade` في `.github/workflows/ci.yml` بـ `push` على `main` و`workflow_dispatch` (ADR-0119) من غير `pull_request`، ومعاه تشغيل ليلي. وخطوة في `Makefile`.
  - `deploy/upgrade-test/testdata`: migration بيعمل `DROP COLUMN` مستخدم (اختبار سلبي بيفشّل خطوة 3).
  - الـ seed بيستخدم نفس مساعدات `deploy/smoke` و`deploy/e2e` بدل ما يتكتب من الصفر (**غير متحقق** من شكل الـ helpers: يتراجع في أول المرحلة).
- **الملفات:** `deploy/upgrade-test/*` (جديد)، `Makefile`، `.github/workflows/ci.yml` (job جديد في آخر الملف)، `deploy/ci/changed-areas.sh` (منطقة `upgrade`)، `docs/development.md` بالنسختين.
- **قبول:**
  - الـ job أخضر على `main` على الـ commit الحالي (الـ base هو `HEAD^1`).
  - migration فيه `DROP COLUMN` على عمود مستخدم بيفشّل الخطوة 3 (الاختبار السلبي).
  - migration `contract` برفع الـ floor بيطلّع `78` في خطوة 3 وبيعدّي الاختبار كـ «متوقع».
  - الاختبار بيفشل لو الـ seed مابقاش ظاهر بعد الترقية (عدّ الصفوف).
  - مفيش `pull_request` في الـ workflow (فحص `grep`).
- **التحقق:** `make upgrade-test` (محليًا بـ Docker أو Podman لـ PostgreSQL، زي `make dev-db`) و`make lint-actions` و`make check`، وتشغيل يدوي لـ `ci` على الـ branch.
- **مراجعة أمنية:** مش إجبارية (مفيش كود إنتاج).

### M10.2: هندسة الـ releases وحزمة Compose (الجزء الأول من U7)
- **الحجم:** M. **الاعتماد:** M10.1 (بوابة «اختبار الترقية أخضر على نفس الـ commit»). **توازي:** لا (بيلمس `release.yml`).
- **المحتوى:**
  - `deploy/release/changelog` (Go من غير اعتماديات): بيقرا `git log` بين الـ tags بـ Conventional Commits ويجمّع `feat` و`fix` و`perf` و`security` و`deprecate` برقم الـ PR، ومنه body الـ GitHub Release.
  - بوابات الإصدار: نوع النسخة (`patch` و`minor` و`major`) بيتحسب من الـ tag اللي قبله؛ patch فيه migration مش `expand` بيفشّل؛ `-- dhow:floor` لازم يشاور على tag موجود؛ و`docs/releases/X.Y.Z.md` و`docs/en/releases/X.Y.Z.md` موجودين بالعناوين الأربعة الثابتة (أهم التغييرات، وإصلاحات أمنية، وإجراءات مطلوبة، وما سيتوقف لاحقًا). وملف `0.1.0.md` الحالي (عنوان واحد) بيتعدّل على القالب.
  - **حزمة Compose** كـ release asset (قرار 6): `compose.yaml` و`init.sh` من `deploy/compose` وصورة داو فيها مثبّتة بـ digest الإصدار بدل `:latest`، داخل `SHA256SUMS` الموقّع بـ cosign.
  - `docs/install/compose.md` و`docs/install/README.md` بالنسختين: «نزّل الحزمة وتحقق منها» بدل «انسخ المستودع».
- **الملفات:** `deploy/release/changelog/` و`deploy/release/dist.sh` و`.github/workflows/release.yml` (الجديد في workflow منفصل لو الملف كبر: حجم `release.yml` 696 سطر الآن، ولم أتحقق لو حد حدود الـ 500 سطر بيطبّق على الـ YAML) و`deploy/compose/compose.yaml` و`docs/releases/`.
- **قبول:**
  - tag تجريبي على fork (`v0.0.1-rc.1`) بيطلّع الأرشيفات وحزمة Compose و`SHA256SUMS` وbundle cosign، والبناء التاني مطابق byte by byte (الفحص الموجود في `release.yml` سطر 406).
  - patch فيه contract migration بيوقف الـ release. ومن غير ملاحظات بالنسختين بيوقف.
  - حزمة Compose بتقوم على Docker نضيف بـ `init.sh` ثم `docker compose up -d` (`make smoke` بالحزمة).
- **التحقق:** `go test -race -count=1 ./deploy/release/...` و`make dist` و`make lint-actions` و`make docs-check` و`make smoke` و`make check`، وtag تجريبي على fork.

### M10.3: الـ feed ومفاتيحه والـ client ونشر الـ metadata (الجزء التاني من U7)
- **الحجم:** L. **الاعتماد:** M10.2، وSabry (الـ ceremony والإعدادات اللي في [الجدول](#مستني-sabry-أو-جهة-خارجية)). **توازي:** الكود لا، `pages.yml` بيتنسّق مع M10.6.
- **المحتوى:** حسب [`Upgrades-and-Help.md`](Upgrades-and-Help.md) قسم 1 وU7: `deploy/release/feed` و`dhow-feed` (`keys init` و`build` و`sign-targets` و`sign-online`)، و**`internal/updatefeed`** (الـ client بـ `go-tuf/v2`: الـ root المتضمّن، والحدود، والرفض، فوق `netguard`، وفحص الـ rollback والـ freeze)، وbranch `tuf-metadata` المحمي، وenvironment `release-feed`، وخطوة الـ metadata في `pages.yml` على `/dhow/updates/`، وjob الـ timestamp الأسبوعي والفحص اليومي والـ issue، وjob المراقبة اليومي (`targets.json` ضد `SHA256SUMS` الموقّع)، و`docs/security/release-keys.md` بالنسختين.
- **الـ root الحقيقي:** الـ PR بيدخل بـ root اختبار، و`1.root.json` الحقيقي بيتعمله commit في PR صغير بعد الـ ceremony وقبل أول tag. وبوابة في `release.yml` بتفشل لو الـ root المتضمّن هو root الاختبار.
- **الاعتماديات:** `go-tuf/v2` v2.4.2 و`filippo.io/age` v1.3.2 (من تحقق يوم 2026-11-02 في الخطة الأصلية)، وبتتأكد تاني (proxy.golang.org وOSV وتاريخ الإصدار) في أول الـ PR لأن فات شهر.
- **قبول:** زي U7: tag تجريبي بيطلّع feed بيتحقق منه client من الصفر؛ تبديل byte بيكسر التحقق؛ `timestamp` قديم بيترفض؛ نشر الوثائق مابيمسحش `/updates/` وتجديد الـ timestamp مابيمسحش الوثائق؛ job الصلاحية بيفتح issue تحت 48 ساعة (ساعة وهمية)؛ مفيش خطوة محتاجة خدمة مدفوعة.
- **التحقق:** `go test -race -count=1 ./deploy/release/... ./internal/updatefeed/...` وfuzz على parser الـ release JSON و`make lint-actions` و`make check`، وtag تجريبي على fork.

### M10.4: فحص التحديثات والسياسة والواجهة (U8)
- **الحجم:** M. **الاعتماد:** M10.3. **توازي:** مع M10.5أ.
- **المحتوى:** موديول `Modules/Updates` (worker بـ advisory lock و`"UpdateFeedState"` والقرار حسب السياسة)، ومجموعة إعدادات `updates` وenv بتاعها (`DHOW_UPDATE_CHECK` و`DHOW_UPDATE_POLICY` و`DHOW_UPDATE_WINDOW` و`DHOW_UPDATE_URL` و`DHOW_UPDATE_CHANNEL`)، والـ API (`GET /system/updates` و`POST /system/updates/check` و`PUT /instance/settings/updates`) بـ `can()` لمالك السيرفر وصف route-table لكل دور، والـ audit، وصفحة «التحديثات» (`/system/updates`) في chunk كسول، وفحوص الـ feed والساعة في doctor، وسؤال «هل يصل السيرفر للإنترنت؟» في الـ installer (بيكتب `DHOW_UPDATE_CHECK=off` في المعزول)، و`docs/install/updates.md` بالنسختين وفيها بالظبط إيه بيتكشف للـ feed ([`Upgrades-and-Help.md`](Upgrades-and-Help.md) «الطلب بيكشف إيه»)، وإيميل عاجل للمالك مع أي release أمني (قرار 0 في ADR-0077، لأن الأوتوماتيك في M11).
- **السلوك في M10:** السياسة الفعّالة إشعار فقط. مفاتيح `Policy` و`Window` بتتسجّل من دلوقتي (شكل قيمة الإعداد مابيتغيّرش، قرار 19) بس `security` و`all` مابيعملوش تثبيت قبل M11، والواجهة بتقول كده. (افتراض في الـ ADR، لو Sabry عايز غيره يقول.)
- **الملفات:** `apps/server/internal/Modules/Updates/` و`Core/Settings` و`App/` (الـ routes) و`packages/openapi/openapi.yaml` + `make gen` و`apps/web/Src/Modules/System/` و`I18n/Locales/Workspace/{Ar,En}.ts` و`apps/server/internal/Core/Installer/Questions.go` و`docs/install/{updates,configuration}.md`.
- **قبول:** زي U8: توقيع غلط أو نسخة metadata أقل أو `timestamp` منتهي أو root مش في السلسلة أو ملف فوق الحد: مرفوض بالكود الصح والحالة القديمة ماتغيّرتش؛ `DHOW_UPDATE_CHECK=off` صفر اتصالات (dialer الاختبار)؛ الطلب مافيهوش header غير `User-Agent: Dhow` و`Accept` و`If-None-Match`؛ instance تانية مابتفحصش طول ما الأولى ماسكة القفل؛ عضو مش مالك مابيشوفش السياسة. و`pnpm size` جوه الميزانية (الأولاني 125.3 من 128 KB، فالصفحة كسولة).
- **التحقق:** `go test -race -count=1 ./internal/updatefeed/... ./apps/server/internal/Modules/Updates/...` و`make gen && git diff --exit-code` و`pnpm lint && pnpm typecheck && pnpm test && pnpm build && pnpm size` و`make docs-check` و`make check`.

### M10.5أ: محرّك الـ updater (الجزء الأول من U9)
- **الحجم:** L. **الاعتماد:** M10.3 (الـ client). النسخة الاحتياطية بتتبرمج على interface وبتتوصّل بـ `internal/backup` بتاع U5 لما M9 يدمج. **توازي:** مع M10.4.
- **المحتوى:** `internal/updater`: الخطوات 0 لـ 8 من [`Upgrades-and-Help.md`](Upgrades-and-Help.md) (flock، وfetch وverify، وstage، وpreflight بـ `migrate dry-run` كـ `User=dhow`، والنسخة الاحتياطية (مع احتفاظ «آخر 3 قبل الترقية» وحد المساحة لو M9 سابتهم لـ M10)، والـ journal بـ fsync، والـ swap، وفحص الصحة 120 + 60 ثانية، والنجاح أو الرجوع بالجدول)، وقواعد الطلب (4 KiB بالكتير و`O_NOFOLLOW` ومالك `dhow` وschema صارم، والنسخة لازم تبقى في feed موقّع وأحدث من المتنصّبة)، والأوامر `dhow-server update apply|status|rollback|recover` في `apps/server/internal/App/UpdateCommand.go`، والـ hook اللي بيمنع `internal/updater` من import graph وضع السيرفر (hook جديد واختباره، حسب `CLAUDE.md`).
- **الملفات:** `internal/updater/` و`apps/server/internal/App/UpdateCommand.go` و`.claude/hooks/dhow_hooks/` + اختباراتها.
- **قبول:** على filesystem وsystemd وهميين: `kill` في كل خطوة من 3 لـ 8 بيخلّص يا على الجديدة يا على القديمة؛ طلب لنسخة أقدم أو مش في الـ feed أو symlink أو 5 KiB أو مش مملوك لـ `dhow`: مرفوض ومفيش تغيير؛ فحص صحة فاشل بيرجّع؛ رجوع فاشل = `NEEDS_ATTENTION` و`dhow` واقف.
- **التحقق:** `go test -race -count=1 ./internal/updater/...` و`make hooks-test` و`make check`.

### M10.5ب: الـ units وزرار التحديث واختبار الـ VM (الجزء التاني من U9)
- **الحجم:** L. **الاعتماد:** M10.4 وM10.5أ **وU5 (M9)**. **توازي:** لا.
- **المحتوى:** الـ units في `deploy/systemd/` (`dhow-update.service` و`.path` و`.timer` و`dhow-update-recover.service` بتقويتها)؛ الـ installer بيركّبهم ويستخدم `internal/updater` في `get.sh --version X` (مفتاح النسخ الاحتياطي بيعمله M9 مش هنا، حسب `M9-Hardening.md`)؛ زرار «حدّث الآن» و«ارجع للنسخة السابقة» (لحد 7 أيام، بخطوة تانية، وتأكيد بكتابة رقم النسخة لو القاعدة هترجع) في `/system/updates`؛ كتابة `/etc/motd.d/50-dhow-update`؛ `docs/install/upgrades.md` بالخطوات والرجوع بالنسختين؛ و`make updater-e2e` (VM بـ systemd حقيقي، ويتضاف لـ `vm-test.yml` أو workflow جديد، ليلي ويدوي).
- **الـ Compose في M10:** مفيش helper. الواجهة بتعرض أوامر الترقية بالـ digest (إشعار بس) لحد U10 في M11.
- **قبول (VM بـ Debian 13 وUbuntu 26.04):** ترقية بالزرار بتنجح؛ نسخة بتفشل فحص الصحة بترجع لوحدها والـ audit والإشعار فيهم السبب؛ `kill -9` للـ helper وreboot في كل خطوة بيخلّص سليم؛ process السيرفر مايقدرش يكتب في `/usr/local/bin` ولا `/etc/systemd` (اختبار من جوه الخدمة)؛ تنصيب بـ `DHOW_UPDATE_CHECK=off` مافيهوش ولا طلب شبكة.
- **التحقق:** `make updater-e2e` و`make smoke` و`go test -race -count=1 ./apps/server/internal/Core/Installer/... ./internal/updater/...` و`make check`، ومراجعة أمنية مستقلة.

### M10.6: موقع الوثائق (ar/en)
- **الحجم:** M. **الاعتماد:** قرار 3 وقرار 4. **توازي:** نعم (مستقل، ولو `pages.yml` اتعمل هنا الأول M10.3 بيضيف عليه).
- **المحتوى (على توصية قرار 3 وقرار 4):** `deploy/docs-site` (Go، بيقرا `docs/` و`docs/en/` وبيطلّع HTML ثابت: `dir="rtl"` للعربي، وتنقّل من قايمة ثابتة، وتبديل اللغة لنفس الصفحة، وروابط داخلية وanchors من نفس قواعد `make docs-check`)، وهدف `make docs-site`، و`.github/workflows/pages.yml` (نشر على push لـ `main` اللي بيلمس الوثائق، وتشغيل يدوي)، وتحويل `DOCS_BASE_URL` في `apps/web/Src/Core/Help/DocsUrl.ts` وقواعد `gen:help` (الروابط المسموحة) للموقع الجديد، وروابط README وREADME.en.
- **قبول:** كل `.md` في `docs/` و`docs/en/` له صفحة؛ صفر رابط داخلي مكسور في الخرج (اختبار بيمشي على الـ HTML)؛ مفيش طلب لنطاق خارجي (خطوط وCDN) في أي صفحة؛ صفحة عربي فيها رابط لنظيرتها الإنجليزي والعكس؛ الموقع بيتبني من الصفر على `main` بتشغيل واحد؛ الواجهة بتفتح الصفحة الصح من زرار «مساعدة» (`DocLinks.ts` باختباره).
- **التحقق:** `go test ./deploy/docs-site/...` و`make docs-site` و`make docs-check` و`pnpm gen:help` ثم `git diff --exit-code` و`pnpm test` و`make lint-actions`.

### M10.7: أداة النقل من Deploy Center v3
- **اتشالت من النطاق يوم 2026-12-03 بقرار Sabry ([ADR-0138](ADR/0138-deploy-center-importer-out-of-scope.md)).** اللي تحت متساب للمرجع.
- **الحجم:** L. **الاعتماد:** M4 وM5 وM6 (خلصوا)، و**شكل تصدير v3 من Sabry** ([الجدول](#مستني-sabry-أو-جهة-خارجية)). **توازي:** نعم.
- **خطوة صفر قبل أي كود:** Sabry يدّي تصدير حقيقي (أو dump للـ schema) منضّف من الأسرار، ويحدد نسخ v3 المدعومة. من غير كده الأداة تتصمّم على تخمين، وده ممنوع. أول commit في الـ PR = ADR لشكل التصدير والتحويل.
- **المحتوى (حسب ADR-0071):** `internal/dcimport` (قراية التصدير من ملف، من غير اتصال بـ v3، وتحويل لخطة: مشاريع وإعداداتها، وأدوار، وأسماء الأسرار والمتغيّرات، وأوامر النشر لـ `.dhow.yml` متحقق منه بـ `internal/pipelinespec`، وأي حاجة مش قابلة للتحويل بأمان بتتعرض «تحويل يدوي» بسببها)؛ والأمر `dhow-server import deploy-center --file F [--dry-run]` في `App/` (أمر مشغّل زي `keys` و`migrate`، بيكتب من خلال الـ services وبيتسجّل في الـ audit، ومفيش كود شبكة جديد)؛ كل سر بيظهر بحالة «محتاج قيمة جديدة» والمشروع مايتنشرش لحد ما كلها تتدخّل؛ مفتاح SSH جديد لكل مشروع بالنص العام بس وتذكير بشيل القديم من `authorized_keys`.
- **غير متأكد منه (يتفحص في أول الـ PR، ما لقيتش إجابته في الكود):** هل `Modules/Secrets` بيدعم سر من غير قيمة أو حالة «محتاج قيمة»، وهل بوابة البيئة بتمنع النشر لو سر ناقص. لو لأ، بيتضاف expand migration وقاعدة في البوابة، وده بيكبّر الـ PR.
- **قبول (من ADR-0071):** قيمة سر في التصدير (canary) مابتوصلش لقاعدة البيانات ولا الـ logs ولا الـ audit ولا خرج الأمر، بـ `internal/leaksweep`؛ `--dry-run` مابيغيّرش ولا صف؛ تشغيل تاني بنفس الملف مابيكرّرش حاجة؛ تصدير ناقص أو ضخم أو مشوّه بيتحدّد بـ حدود وبيفشل بكود واضح؛ `FuzzDeployCenterExport` في `FUZZ_TARGETS`.
- **الوثائق:** `docs/guides/import-deploy-center.md` بالنسختين: ليه ماتنقلش الأسرار، وقايمة تدوير لكل نوع سر (توكنات وكلمات سر ومفاتيح SSH).
- **التحقق:** `go test -race -count=1 ./internal/dcimport/... ./apps/server/internal/App/... ./internal/leaksweep/...` و`make fuzz-one FUZZ_TARGET=internal/dcimport:FuzzDeployCenterExport` و`make docs-check` و`make check`.

### M10.8: عقود التوافق (U12) وشيل النسخة من `/meta`
- **الحجم:** M. **الاعتماد:** U2 (خلص). **توازي:** نعم.
- **المحتوى:** `Config/Deprecations.go` وجدول `"ConfigImports"` (expand) وقواعد الإعدادات القديمة والجديدة؛ middleware الـ `Deprecation` و`Sunset` و`Link` وعدّ الاستخدام لكل API token، و`deprecated` و`x-dhow-sunset` في `openapi.yaml`؛ نافذة N وN-1 في `internal/pipelinespec` وتحذيرات `dhow lint`؛ هيكل `dhow migrate` (`--check` بيقول «مش محتاج» لحد ما تبقى نسخة 2) في `apps/cli`؛ جدول «متغيرات اتغيّرت» في `docs/install/configuration.md`؛ و**شيل `Version` و`Commit` من `/meta` العام** (قرار 8 في ADR-0077، لسه موجودين في `openapi.yaml` سطر 6861) مع إبقائهم في `ServerBuild` بعد الدخول، وتعديل أي كود واجهة بيعتمد عليهم (ما فحصتش مين بيستخدمهم، يتفحص أول الـ PR). قبل GA ده تغيير عقد بيمشي بالـ headers لمدة release.
- **قبول:** زي U12: متغيّر قديم بس شغّال وتحذير، والاتنين بقيم مختلفة الإقلاع بيقف؛ endpoint متعلّم `deprecated` بيرجّع الـ headers التلاتة والـ audit بيعدّ؛ `dhow migrate --check` على ملف حديث خروجه `0`؛ مفيش اتصال شبكة من `dhow`؛ `/meta` من غير دخول مافيهوش النسخة.
- **التحقق:** `go test -race -count=1 ./apps/server/internal/Config/... ./internal/pipelinespec/... ./apps/cli/...` و`make gen && git diff --exit-code` و`pnpm typecheck && pnpm test` و`make docs-check` و`make check`.

### M10.9: تحصين التنصيب للبيتا
- **الحجم:** M. **الاعتماد:** M10.4 وM10.5ب (نفس ملفات `Core/Installer`) وU5 (عمر النسخة). **توازي:** لا.
- **المحتوى:**
  - فحوص doctor المؤجلة من M7.9 ([`Status.md`](Status.md)): مصدر كل إعداد (من ملف البيئة)، وعمر آخر نسخة احتياطية، وفحوص الـ host اللي بيكتبها `dhow-update.timer` في `status.json`، بنفس جمل `dhow-server doctor` والواجهة.
  - تنصيب السيرفر على Debian 13 وUbuntu 26.04 تحت QEMU (`vm-test.yml` النهارده بيجرّب الـ runner على Debian 13 بس).
  - `docs/install/README.md` يترتب على «الطريقة الموصى بيها للبيتا»، وصفحة `docs/install/` فيها خطوات الترقية والرجوع الجديدة.
  - **تجارب الجهاز الحقيقي** (يدوية، [الجدول](#مستني-sabry-أو-جهة-خارجية)): `deploy/m6-demo/run.sh` على VPS نضيف بـ Debian 13 (شرط إغلاق M6 الباقي)، وcertbot وCloudflare وIPv6 الحقيقيين من [`Status.md`](Status.md)؛ نتايجها بتتكتب في `docs/install/reverse-proxy.md` بالنسختين.
- **قبول:** doctor بيقول سبب كل فحص فاشل بخطوة حل، وبصلاحية مالك السيرفر بس؛ التنصيب على الجهازين في الـ VM بيعدّي ويعمل `doctor` أخضر؛ تجارب الـ VPS متسجّلة بتاريخها.
- **التحقق:** `go test -race -count=1 ./apps/server/internal/Core/Installer/...` و`make vm-test DISTRO=debian-13` و`make smoke` و`make docs-check` و`make check`.

### M10.10: القفل: المجتمع وملاحظات الإصدار والمراجعة
- **الحجم:** M. **الاعتماد:** كل اللي قبله، وM9 قفلت. **توازي:** لا.
- **المحتوى:**
  - قنوات المجتمع على توصية قرار 7: `.github/ISSUE_TEMPLATE/` (فورم للأخطاء، وللطلبات، والمشكلات الأمنية بتحوّل لـ `SECURITY.md`)، و`.github/CODE_OF_CONDUCT.md`، و`docs/community.md` بالنسختين وفيه مكان السؤال ومكان الأخطاء ومدة الرد المتوقعة، وروابط في README.
  - ملاحظات إصدار أول tag بالنسختين على قالب M10.2.
  - §16 في `docs/security-model.md` (بالنسختين): جدول تهديدات الـ feed والـ updater والنسخ الاحتياطي والـ importer، كل صف بضابطه ومسار اختباره، والمخاطر المقبولة (منها قبول Sabry لمفتاح targets الواحد، [`Upgrades-and-Help.md`](Upgrades-and-Help.md) جدول التهديدات).
  - `docs/roadmap.md`: M10 خلصت، وتصحيح الجهد من «M» لحجمه الفعلي (الجدول فوق مجموعه XL)، و`Plan/Status.md`.
  - أول tag عام (من GitHub، مش من الـ agent: الـ proxy بيرفض رفع الـ tags، [`Status.md`](Status.md)).
- **قبول:** `make check` أخضر، وتشغيل `deploy/m6-demo/run.sh` وdemo الليلي أخضرين على `main`، ومراجعة أمنية مستقلة لـ M10 بلا Critical أو High، وfeed على الـ Pages بيتحقق منه client من الصفر على tag حقيقي، وترقية بالزرار من tag لـ tag على VM.
- **التحقق:** `make check` و`make docs-check` و`make lint-actions` وتشغيل يدوي لـ `demo.yml` و`updater-e2e` على `main`.

## التوازي

| المسار | الـ PRs | بيلمس (خاص بيه) |
|---|---|---|
| أ (الإصدار والـ feed) | M10.1 ثم M10.2 ثم M10.3 | `deploy/upgrade-test/`، `deploy/release/`، `release.yml`، `internal/updatefeed/` |
| ب (الوثائق) | M10.6 | `deploy/docs-site/`، `pages.yml`، `DocsUrl.ts`، `GenHelp.mjs` |
| ج (النقل) | M10.7 | `internal/dcimport/`، `App/ImportCommand.go`، `docs/guides/import-deploy-center.md` |
| د (التوافق) | M10.8 | `Config/Deprecations.go`، `Core/Middleware`، `internal/pipelinespec`، `apps/cli` |
| هـ (التحديث) | M10.4 وM10.5أ بالتوازي بعد M10.3، ثم M10.5ب | `Modules/Updates/`، `internal/updater/`، `deploy/systemd/` |
| و (القفل) | M10.9 ثم M10.10 | `Core/Installer/Doctor*`، `.github/ISSUE_TEMPLATE/`، `docs/security-model.md` |

**ملفات مشتركة، وفيها ترتيب دمج مش توازي:**

| الملف | اللي بيلمسه | القاعدة |
|---|---|---|
| `packages/openapi/openapi.yaml` وكل المتولّد منه (`Schema.d.ts` وـ`*.gen.go`) | M10.4 وM10.5ب وM10.8 | واحد في المرة، وبعد الـ rebase `make gen` ثم `git diff --exit-code` |
| `.github/workflows/pages.yml` | M10.6 (بيعمله) وM10.3 (بيضيف الـ metadata) | M10.6 الأول، أو M10.3 بيعمله بخطوة الوثائق فاضية ويضيف M10.6 بعده |
| `Makefile` | M10.1 وM10.5ب وM10.6 | تعارض سطور في الآخر، حلّه بالـ rebase |
| `apps/server/internal/Core/Installer/*` | M10.4 ثم M10.5ب ثم M10.9 | بالترتيب ده |
| `apps/web/Src/I18n/Locales/Workspace/{Ar,En}.ts` وكتالوجات `I18n.Fix.*.go` | M10.4 وM10.5ب وM10.8 | مفاتيح جديدة بس، والتعارض سهل |
| `docs/install/configuration.md` و`docs/install/upgrades.md` | M10.4 وM10.8، وM10.5ب وM10.9 | كل الأربعة بالنسختين |
| `Plan/Status.md` و`docs/roadmap.md` | **ماحدش من الـ agents المتوازيين** | بتتحدّث بعد كل دمج من الحلقة الرئيسية بس |

أقصى توازي: **4 agents** في الأول (M10.1 وM10.6 وM10.7 وM10.8)، وبعد M10.3 **اتنين** (M10.4 وM10.5أ) مع M10.7 وM10.8 لو لسه شغّالين.

## إجابات Sabry (2026-12-03)

| القرار | الإجابة | ملاحظة |
|---|---|---|
| 1 أول tag وقناته | **أ (بالتوصية)** | `v0.1.0` عادي على `stable` |
| 2 أول tag عام إمتى | **أ** | بعد M10.5ب وقفل M9 |
| 3 مولّد موقع الوثائق | **أ (بالتوصية)** | مولّد صغير بـ Go في `deploy/docs-site` |
| 4 مكان الموقع | **أ** | GitHub Pages من غير دومين. محتاج تفعيل Pages مرة من إعدادات الريبو |
| 5 أداة النقل من Deploy Center | **اتشالت من النطاق** | قرار Sabry يوم 2026-12-03 بعد ما اتسأل على التصدير ([ADR-0138](ADR/0138-deploy-center-importer-out-of-scope.md)). النقل يدوي |
| 6 حزمة Compose | **أ (بالتوصية)** | أرشيف جوه `SHA256SUMS` الموقّع |
| 7 قنوات المجتمع | **أ** | Issues وDiscussions وCoC بس |
| 8 تجارب الجهاز الحقيقي | **ج** | بتتأجّل لبعد أول فرق. فحص QEMU في M10.9 بيفضل، و**خطر مقبول:** DNS وCloudflare وIPv6 الحقيقيين مش متجرّبين قبل أول tag |

«بالتوصية»: Sabry طلب يتسأل في اللي محتاجه منه بس، فالقرارات التقنية اتاخدت بتوصية الخطة. تتغيّر بطلب منه.

المراجعة الأمنية للـ feed والـ updater داخلية مستقلة ([ADR-0120](ADR/0120-internal-security-review-only.md)). القرارات تحت متسابة للمرجع.

## قرارات مطلوبة من Sabry

### قرار 1: تسمية أول tag وقناته
`get.sh` من غير `--version` بيقرا `releases/latest` (`deploy/install/get.sh` سطر 53)، وGitHub بيتجاهل الـ pre-releases في الرابط ده. والـ updater مابيثبّتش `rc` إلا للي اختار القناة (ADR-0077).

| الخيار | الأثر |
|---|---|
| أ. `v0.1.0` عادي (مش pre-release)، والقناة `stable`، والبيتا مكتوبة في الملاحظات والـ README | `get.sh` والـ feed والـ updater كلهم بيشتغلوا من غير خطوات زيادة، وملف `docs/releases/0.1.0.md` موجود أصلًا. الثمن: الاسم مابيقولش «تجريبي» لوحده |
| ب. `v0.1.0-rc.1` وبعده | الاسم صريح. الثمن: `get.sh` من غير `--version` مابيلاقيش latest، وكل مستخدم لازم يختار قناة `rc` ومفيش تحديث تلقائي ليه. ده يكسر تجربة البيتا نفسها |
| ج. `v0.9.0` | بيدّي إحساس قرب GA. الثمن: بيحرق رقم، وبيوعد باستقرار مش مضمون |

**التوصية: أ.** البيتا لازم تتنصّب وتتحدّث بنفس مسار GA بالظبط، فده اللي بنختبره. و`-rc.1` على fork للتجربة الداخلية بس.

### قرار 2: أول tag عام إمتى؟
الـ helper هو الـ binary المتنصّب نفسه (`dhow-server update`، قرار 2 في ADR-0077). أول فريق بيتنصّب على نسخة من غيره أول ترقية ليه هتبقى يدوي ومن غير نسخة احتياطية أوتوماتيك.

| الخيار | الأثر |
|---|---|
| أ. بعد M10.5ب وM9 | أول تنصيب فيه التحديث بزرار والـ feed. تأخير أكبر قبل أول مستخدم بره |
| ب. بعد M10.4 (إشعار بس) | أسرع، وأول ترقية يدوية بـ `get.sh`. الثمن: أول ترقية للفرق دي بتتعمل بإيد، وإحنا لسه ماجرّبناش الـ updater على حد |
| ج. بعد M10.10 كله | نفس أ مع قفل المجتمع والمراجعة. الفرق ساعات، بس أي تأخير في الـ docs بيعطّل |

**التوصية: أ.** ومعاها tag تجريبي على fork بعد M10.3 لتجربة الـ feed. ومهما كان الخيار، مفيش tag لفرق بره قبل قفل M9.

### قرار 3: مولّد موقع الوثائق
| الخيار | الأثر |
|---|---|
| أ. مولّد صغير بـ Go في الريبو (`deploy/docs-site`) | من غير Node ولا اعتماديات كتير (مكتبة Markdown مثبّتة بنسخة، تتأكد في الـ PR)، RTL بالتحكم الكامل، ونفس قواعد `docs-check`. الثمن: إحنا بنصون النظام والقوالب، ومفيش بحث في أول نسخة |
| ب. VitePress | بحث وتنقل جاهزين. الثمن: شجرة اعتماديات npm كبيرة تتفحص (سياسة داو: اعتمادية بس لما تشيل تعقيد حقيقي)، ودعم الـ RTL والعربي محتاج اختبار ما اتجرّبش في الريبو (غير متأكد منه)، وADR-0064 رفض أداة بناء للوثائق وقتها |
| ج. mkdocs-material | نفس ب مع Python وpip في الـ CI |

**التوصية: أ.** صفحاتنا Markdown بسيطة بجداول وكود (الجداول والكود بيتفحصوا أصلًا حرف بحرف)، فالمولّد صغير. والبحث موجود في `/help`، ولو الفرق طلبوه بعد البيتا يتضاف.

### قرار 4: فين الموقع يتنشر؟
قاعدة Sabry الافتراضية (VPS وNginx) قدّام قاعدة ADR-0077 «كله ببلاش، ومفيش دومين». الـ feed مثبّت في الـ binary على `https://khaymah.github.io/dhow/updates/`، والـ client مابيتبعش redirects على الـ metadata.

| الخيار | الأثر |
|---|---|
| أ. GitHub Pages على `khaymah.github.io/dhow/` (من غير دومين) | ببلاش، وworkflow واحد (`pages.yml`) للموقع والـ feed زي الخطة، ومفيش سيرفر يتصان. الثمن: العنوان مش مميّز، ومفيش header controls |
| ب. VPS بتاع Sabry بـ Nginx ودومين، والـ Pages للـ feed بس | عنوان مميّز وتحكم كامل في الـ headers. الثمن: دومين وصيانة سيرفر على Sabry، ونشر بـ rsync أو سر في الـ CI، والموقع بيقع لو الـ VPS وقع |
| ج. دومين مخصص على نفس الـ Pages | عنوان مميّز من غير سيرفر. **الثمن خطير:** GitHub بيعمل redirect من `khaymah.github.io/dhow` للدومين، فالـ clients القديمة بتفشل في تحميل الـ metadata. ما أنصحش بيه |

**التوصية: أ.** لو Sabry عايز دومين بعدين، نعمل ب ونسيب الـ Pages للـ feed بس، من غير ما نلمس عنوان الـ feed.

### قرار 5: شكل أداة النقل من Deploy Center
| الخيار | الأثر |
|---|---|
| أ. أمر مشغّل `dhow-server import deploy-center --file` (مع `--dry-run`) | بيكتب من خلال الـ services والـ audit من غير endpoint جديد ولا كود شبكة، وبيتحكم فيه صاحب الجهاز. الثمن: بيتشغّل على جهاز السيرفر (مش من المتصفح) |
| ب. أمر في الـ CLI `dhow` بيطلّع خطة JSON و`.dhow.yml`، والتطبيق بعدين بإيد | ماتلمسش القاعدة. الثمن: الـ CLI ممنوع منه الشبكة (`docs/cli.md`)، فالتطبيق بقى يدوي والأسماء كتير |
| ج. رفع الملف من الواجهة | أسهل للمستخدم. الثمن: endpoint رفع جديد بملف غير موثوق، وسطح هجوم وجلسة وخطوة تانية، وأكبر PR |

**التوصية: أ.** الأقل سطح هجوم، وبيتجرّب بـ `--dry-run` قبل أي كتابة، وبيتناسب مع `keys` و`migrate`. الواجهة ممكن تتضاف بعد أول فرق.

### قرار 6: توزيع حزمة Compose
| الخيار | الأثر |
|---|---|
| أ. أرشيف `dhow-compose_<v>.tar.gz` (compose.yaml وinit.sh بصورة مثبّتة بالـ digest) داخل `SHA256SUMS` الموقّع، والوثائق تقول نزّل وتحقق | نفس مسار التحقق بتاع باقي الملفات، ومفيش `:latest`، وبيتبني بـ reproducible. الثمن: خطوة بناء زيادة في `release.yml` |
| ب. أ + `get.sh --component compose` | أسهل للمستخدم. الثمن: كود زيادة في `get.sh` واختباراته |
| ج. نسيب «انسخ المستودع أو نزّل الملفين من الـ tag» | من غير شغل. الثمن: ملفين من غير توقيع، و`:latest` افتراضي، ومفيش digest مثبّت |

**التوصية: أ.** (ب ممكن بعد البيتا لو الناس طلبوه).

### قرار 7: قنوات المجتمع
| الخيار | الأثر |
|---|---|
| أ. GitHub Issues بفورم وGitHub Discussions وCoC فقط | ببلاش، وكل حاجة جنب الكود، ومفيش حساب جديد. الثمن: الفرق العربية بتفضّل المحادثة السريعة، والرد بياخد وقت |
| ب. أ + مجموعة محادثة واحدة (Telegram أو Discord أو Matrix) | رد أسرع وإحساس مجتمع. الثمن: وقت إشراف على Sabry الوحيد، وسياسة سلوك، وقاعدة إن الأسرار والسجلات ماتتنشرش في الشات |
| ج. قنوات متعددة من الأول | أوسع. الثمن: وقت ما عندوش، والمجتمع الصغير بيتفرّق |

**التوصية: أ في M10.10، وب لما أول فريق بره يطلبها** بقرار منك واسم قناة واحدة. الوقت عندك هو العنصر الناقص.

### قرار 8: تجارب الجهاز الحقيقي
المؤجّل من [`Status.md`](Status.md): `deploy/m6-demo/run.sh` على Debian 13 نضيف، وcertbot وCloudflare وIPv6.

| الخيار | الأثر |
|---|---|
| أ. Sabry يشغّلها مرة على VPS بتاعه بقايمة خطوات من M10.9، قبل أول tag | حقيقية (نطاق وشهادة وشبكة). الثمن: نص يوم منه |
| ب. نقيسها على QEMU في الـ CI فقط | أوتوماتيك وببلاش. الثمن: مفيش DNS ولا Cloudflare ولا IPv6 حقيقي، يعني ما بتثبتش اللي المطلوب |
| ج. تتأجّل لبعد أول فرق | من غير شغل دلوقتي. الثمن: أول فريق بره هو اللي يكتشف |

**التوصية: أ.** و(ب) بتتعمل كمان في M10.9 لأن ليها قيمة، بس مابتغنيش عن أ.

## مستني Sabry أو جهة خارجية

| البند | مين | المطلوب بالظبط | بيعطّل | متى |
|---|---|---|---|---|
| قفل M9 (المراجعة الخارجية واختبار الاختراق، وU5) | M9 وجهة خارجية | M9 تخلص بلا Critical أو High. (ADR-0068: شرط ما بيتأجّلش قبل أي إعلان عام) | M10.5ب وM10.10 وأول tag عام | قبل أول tag |
| دومين واستضافة الموقع | Sabry | قرار 4. لو أ: تفعيل GitHub Pages بمصدر Actions (Settings ثم Pages ثم Source: GitHub Actions). لو ب: دومين وVPS وسر نشر | M10.6 والـ feed | أول M10.6 |
| مفتاح توقيع الـ feed (الـ ceremony) | Sabry شخصيًا | USBين، وDebian Live من غير شبكة، وpassphrase 7 كلمات diceware بنسخة ورقية منفصلة، وتشغيل `dhow-feed keys init`، وقيمة `1.root.json` تتسلّم للـ repo. الخطوات في [`Upgrades-and-Help.md`](Upgrades-and-Help.md) | root حقيقي في M10.3 وأول tag | قبل أول tag |
| توقيع `targets.json` لكل release | Sabry | نفس الجهاز والـ USB مع كل tag (بما فيها التجريبي لو عايزه بالمفاتيح الحقيقية) | كل release | مع كل tag |
| إعدادات GitHub للـ feed | Sabry (admin) | environment `release-feed` بـ secrets، وحماية branch `tuf-metadata`، والـ agents مابيقدروش يعملوا ده من الجلسة | M10.3 | قبل tag التجريبي |
| أول tag | Sabry | الـ tag بيتعمل من GitHub نفسه (الـ proxy بيرفض رفع الـ tags، [`Status.md`](Status.md)) | M10.10 | حسب قرار 2 |
| مستودع `Khaymah/dhow-action` والسر `DHOW_ACTION_DEPLOY_KEY` | Sabry | يتعمل الريبو والسر قبل أول tag وإلا job `mirror-action` بيفشل ([`Status.md`](Status.md)، سطر 180) | أول tag | قبل أول tag |
| ~~تصدير Deploy Center v3~~ | Sabry | مابقاش مطلوب: M10.7 اتشالت من النطاق (ADR-0138) | — | — |
| VPS نضيف بـ Debian 13 (وUbuntu 26.04 لو متاح) ونطاق حقيقي | Sabry | قرار 8: تشغيل القايمة، وتجارب certbot وCloudflare وIPv6 | M10.9 | قبل أول tag |
| فرق البيتا الأولى | Sabry | أسامي فريقين أو تلاتة مستعدين يشغّلوا داو في الإنتاج (شرط الخلاص نفسه)، ومنهم مين على GitHub وGitLab | قياس نجاح M10 | قبل M10.10 |
| قنوات المجتمع | Sabry | قرار 7: تفعيل Discussions على الريبو، واسم جهة اتصال لـ CoC | M10.10 | M10.10 |
| متبقّي من M7 | Sabry | توقيع `A11y-Manual-Checklist.md` ومراجعة `M7-Arabic-Copy-Review.md` | مش بيعطّل كود، بس لازم قبل الإعلان | قبل الإعلان |
| حسابات اختبار GitHub App وGitLab (M4.5 وM4.6) | Sabry | حسابات اختبار، لو عايز المزوّدين دول في البيتا بدل Git العام | مش بيعطّل M10 | اختياري |

## المخاطر
| الخطر | التخفيف |
|---|---|
| **الجهد:** `docs/roadmap.md` مقدّر M10 بحجم «M»، ومجموع الـ PRs فوق XL (U7 وU9 لوحدهم L وXL) | المراحل متقسّمة لـ PRs بحجم محدّد، وبتتوزّع على 4 مسارات، وتتصحّح الخانة في M10.10. لو الوقت ضاق، الأولوية: M10.1 ثم M10.2 ثم M10.3 ثم M10.5 (الأمان والتحديث)، وM10.7 (النقل) يتأخّر لو أول فرق مش جاية من Deploy Center، وM10.8 يلحق بالبيتا بعد أول tag لأنه تغيير عقود مش شرط تنصيب |
| **U5 (النسخ الاحتياطي) في M9 ومتأخر:** M10.5ب وM10.9 واقفين عليه | M10.5أ بيتبرمج على interface وfake، فالشغل مايقفش. ولو M9 اتأخرت، U5 بيتسحب لأول M10.5ب بقرار منك |
| **عنوان الـ feed مثبّت في الـ binary:** أي تغيير بعد أول tag محتاج release، والنسخ القديمة بتفضل تقرا القديم ([`Upgrades-and-Help.md`](Upgrades-and-Help.md) «تغيير الـ URL بعدين») | قرار 4 أ، وماحدش يعمل دومين مخصص على نفس الـ Pages |
| **جهاز Sabry وقت التوقيع هو أضعف حلقة** وفقد الـ passphrase والـ USBين = أسوأ حالة | الـ ceremony المكتوب، والـ USBين في مكانين، وjob المراقبة اليومي بيقارن `targets.json` بـ cosign، والمقبول موثّق في جدول التهديدات |
| **الـ updater بيشتغل root:** ثغرة فيه = تصعيد صلاحيات | الطلب رقم نسخة بس بـ schema صارم، والـ helper هو الـ binary المتنصّب، وفصل الـ import graph بـ hook، ومراجعة مستقلة إجبارية، و`kill -9` في كل خطوة |
| **شكل تصدير v3 مجهول:** ما لقيتش أي إشارة ليه في الريبو، فتقدير M10.7 غير مؤكد | خطوة صفر في M10.7 (التصدير من Sabry) وADR قبل الكود، ولو الشكل أعقد من المتوقع بيتقسم PRين |
| **تعارض ملفات مشتركة** (`openapi.yaml` وكتالوجات النصوص وملفات `Installer` و`Makefile`) بين agents متوازيين | جدول الملكية فوق، والدمج واحد في المرة للملفات المشتركة، و`make gen` بعد كل rebase |
| **حجم `release.yml` (696 سطر)** وزيادة عليه | الجديد في workflows منفصلة (`pages.yml` وupdater e2e)، ومش متأكد لو حد الـ 500 سطر بيتطبّق على الـ YAML |
| **الـ CI على `main` بس** (ADR-0119): مشكلة في workflow جديد بتظهر بعد الدمج | تشغيل `workflow_dispatch` على الـ branch لأي PR بيلمس workflow أو الـ release قبل الدمج، وtag تجريبي على fork |
| **Dependabot:** الـ pins في الصور (Alpine) بتتكسر وبتوقّع الـ release والـ demo | الصيانة الدورية زي #171، والـ demo الليلي بيكشفها، وبوابة الـ release بتتأكد إن الصور اتبنت |
| **GitHub وGitLab عن طريق Git عام بس** في البيتا لحد M4.5 وM4.6 (ADR-0068 حطّهم في أول نسخة) | موثّق في الوثائق وفي ملاحظات الإصدار، والفرق تستخدم deploy key وwebhook؛ وسؤال لـ Sabry في [الجدول](#مستني-sabry-أو-جهة-خارجية) |
| **Pages وGitHub نفسهم نقطة فشل** للـ feed | الـ updater fail closed بدون ضرر (مفيش تحديث)، وزرار الترقية اليدوي بـ `get.sh` شغّال، والعملاء بيحذّروا بعد 3 أيام |
| **عربي الوثائق والواجهة الجديدة** | hook العربي المبسّط (ADR-0062)، و`make docs-check`، ونصوص M10 الجديدة تتضاف لمراجعة Sabry |
| **قياس شرط الخلاص ما فيهوش بيانات** («أول فرق في الإنتاج» ما لهوش رقم) | يتحدد في قرار فريق البيتا: عدد الفرق وكل فريق بيشتغل أسبوعين على الأقل من غير Critical، ويتسجّل في `Plan/Progress/` |

## الوثائق (بالنسختين، و`make docs-check`)
| الملف | المرحلة |
|---|---|
| `docs/install/updates.md` (جديد: إيه بيتكشف، والقفل، والسياسة) | M10.4 |
| `docs/install/upgrades.md` (الترقية بالزرار والرجوع، فوق اللي فيها) | M10.5ب |
| `docs/security/release-keys.md` (جديد) | M10.3 |
| `docs/guides/import-deploy-center.md` (جديد) | M10.7 |
| `docs/install/{compose,README,configuration,reverse-proxy}.md` | M10.2 وM10.4 وM10.8 وM10.9 |
| `docs/community.md` (جديد) وREADME وREADME.en | M10.10 |
| `docs/releases/<v>.md` على القالب | M10.2 وM10.10 |
| `docs/security-model.md` §16، و`docs/roadmap.md` | M10.10 |
| `CLAUDE.md` (أمر `docs-site` وهيكل `internal/updater` و`internal/dcimport` والـ hook الجديد) | M10.5أ وM10.6 وM10.7 |

## الاختبارات: إيه بيشتغل فين
| الاختبار | كل دمج على `main` | ليلي أو يدوي | قبل كل release |
|---|---|---|---|
| `internal/updatefeed` وـ`internal/updater` (حدود، ورفض، وkill في كل خطوة) | نعم | — | — |
| `make upgrade-test` | نعم (لو بيلمس `apps/server` أو الـ migrations أو `Config`) | نعم | نعم، من آخر tag |
| `make updater-e2e` (VM: ترقية، ورجوع، وقطع كهربا) | — | نعم، ويدوي | نعم، Debian 13 وUbuntu 26.04 |
| `make docs-site` وروابط الخرج | نعم | — | نعم |
| leak sweep للـ importer ولمفتاح النسخ الاحتياطي | نعم | نعم | نعم |
| fuzz: parser الـ release JSON وتصدير Deploy Center وقارئ النسخة الاحتياطية | قصير | 30 دقيقة | — |
| `deploy/m6-demo/run.sh` على VPS حقيقي | — | يدوي مرة (قرار 8) | قبل أول tag |
