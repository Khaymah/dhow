# خطة M11: أول نسخة production (GA)

**الحالة:** مقبولة. Sabry جاوب يوم 2026-12-03 (القسم «إجابات Sabry» تحت).

## الهدف
شرط خلاص M11 في `docs/roadmap.md` (الصف M11): **إصدار GA، وتحديث أمني يفشل في فحص الصحة بيرجع لوحده في اختبار E2E.** ده معناه:
- **ضمانات الترقية:** التحديث الأمني (patch فيه expand بس) بيتثبّت لوحده جوه نافذة الصيانة بنسخة احتياطية قبله ورجوع أوتوماتيك لو فحص الصحة فشل. على binary وsystemd وعلى Compose بالـ installer، والـ runner بيحدّث نفسه.
- **توافق N وN-1:** السيرفر الأحدث والأقدم، والـ runner الأحدث والأقدم، والـ schema، بيشتغلوا مع بعض، وCI بيثبت ده من أول PR، وقبل كل release من آخر tag فعلي.
- **إصدارات موقّعة ومعلنة:** كل أرشيف وصورة موقّعين (موجود)، والـ feed موقّع (M10)، وفي طريقة موثّقة للمستخدم يتحقق بإيده، وآلية إعلان أمني (GHSA وحقل `Security` في الـ feed) متجرّبة من أولها لآخرها.
- **الاستقرار:** مفيش finding مفتوح Critical أو High من M9، وكل الـ jobs الليلية خضرا على `main` أسبوع ورا بعض، وقايمة [إصدار GA](#قايمة-إصدار-ga-البوابة-الأخيرة) كلها متعلّمة.

المراجع:
- [`Upgrades-and-Help.md`](Upgrades-and-Help.md) (المراحل U3 وU10 وU11 وجدول الاختبارات وEdge cases وجدول التهديدات) و[ADR-0077](ADR/0077-upgrades-migrations-and-update-policy.md): المصدر الأساسي. الخطة دي بتنفّذ حصة M11 منها وبتقسمها على PRs.
- [ADR-0068](ADR/0068-first-production-release-scope.md) (نطاق أول نسخة، وM11 «زي الخطة»)، و[ADR-0119](ADR/0119-ci-runs-on-main-only.md) (الـ CI على `main` والتشغيل اليدوي)، و[ADR-0058](ADR/0058-graded-kill-and-chaos-suite.md) (الـ chaos)، و[ADR-0066](ADR/0066-runner-install-and-encrypted-identity.md) (هوية الـ runner المشفّرة).
- [`Finish-To-GA.md`](Finish-To-GA.md): قايمة المتابعة بين الجلسات (الموجة 3).
- شكل الخطة من [`M7-Product-UI.md`](M7-Product-UI.md) و[`M6-Deploy-Targets.md`](M6-Deploy-Targets.md).

**قبلها:**
- **M9 (التحصين):** مفيش tag قبل ما كل finding Critical وHigh يتقفل، والمراجعة الخارجية واختبار الاختراق خلصوا (ADR-0068: شرط ما بيتأجّلش قبل أي إعلان عام). M9 هو اللي بيبني U5 (النسخ الاحتياطي، `internal/backup`).
- **M10 (النسخة التجريبية العامة):** بيبني U7 (الـ feed والمفاتيح و`release.yml` البوابات) وU8 (الفحص والسياسة) وU9 (الـ updater وزرار «حدّث الآن» والرجوع) وU12 (عقود الإعدادات والـ API و`.dhow.yml`). M11 بيبني فوقهم.
- **اللي مش شرط:** M4.5 وM4.6 مش شرط للشغل التقني هنا، بس هم شرط للـ GA نفسه (نطاق ADR-0068 فيه GitHub App وGitLab)، وده في القايمة تحت.

## اللي موجود واللي ناقص (من مسح الكود يوم 2026-12-03)

| المجال | الموجود | الناقص |
|---|---|---|
| **توقيع الإصدارات** | `.github/workflows/release.yml` (696 سطر): على tag `v*` بيبني الصورة ويوقّعها بـ `cosign sign` (سطر 91)، وSBOM بـ `anchore/sbom-action` وattestation (102 لـ 118)، وprovenance، وصور `dhow-git` و`dhow-deploy-ssh` و`dhow-deploy-compose` موقّعة، و`sign-binaries` بيوقّع `SHA256SUMS` بـ `cosign sign-blob --bundle` (سطر 463)، وjob `verify-install` بيجرّب `get.sh` على أرشيف سليم ومزوّر (سطر 496)، و`publish-binaries` وjob `mirror-action` | مفيش ولا tag اتعمل، فالـ workflow عمره ما اشتغل على tag حقيقي. مفيش `dhow-release.json` ولا TUF (M10، U7). مفيش بوابات النوع والـ floor (M10، U7) |
| **التحقق من التوقيع عند المستخدم** | `deploy/install/get.sh` (149 سطر): الـ checksum دايمًا، وcosign لو موجود على الجهاز، وإجباري لو المصدر مخصّص (`DHOW_DOWNLOAD_URL` أو `DHOW_REPO`) | صفحة وثائق للمستخدم بتشرح التحقق اليدوي من الصورة والأرشيف والـ SBOM. مفيش `docs/security/release-keys.md` (M10) ولا `docs/install/updates.md` |
| **الـ migrations والتوافق** | `Database/Migrations/Compat_test.go` وقواعد M1 لـ M11 في `.claude/hooks/dhow_hooks/migration_rules.py` (U1)، و`Migrator.go` و`State.go` و`DryRun.go` و`Plan.go` (U2)، و`"Instance"."SchemaFloor"` في `00050_schema_floor_server_instances.sql`، و`dhow-server migrate status\|plan\|dry-run`، والرمز `78` في `deploy/systemd/dhow.service` (`RestartPreventExitStatus=78 79`) | **اختبار الترقية الحقيقي (U3):** مفيش `deploy/upgrade-test` ولا `make upgrade-test` ولا job `upgrade`. يعني «binary N-1 على schema N» مثبوت بالقواعد النصية بس، مش بتشغيل فعلي |
| **الـ backfills** | `Core/Backfill` و`00053_backfills.sql` (U4، #92) | — |
| **النسخ الاحتياطي** | مفيش. `internal/backup` و`dhow-server backup` مش موجودين (U5، M9). الوثائق بتقول «خد نسخة احتياطية» بإيد في `docs/install/{compose,binary-systemd}.md` | U5 من M9. M11 بيفترض إنه خلص |
| **الـ updater** | مفيش `internal/updater` ولا `internal/updatefeed` ولا units للتحديث في `deploy/systemd/` (فيه `dhow.service` و`dhow-runner.service` بس) | U8 وU9 في M10 |
| **التثبيت** | `internal/installer` والـ engine، و`Core/Installer/{Install,Doctor}.go` و`dhow-server install\|doctor\|uninstall` (`Core/Installer/Installer.go:13`)، و`deploy/compose/compose.yaml` بـ `image: ${DHOW_IMAGE:-ghcr.io/khaymah/dhow:latest}` (سطر 61، بالـ tag مش بالـ digest) | تركيب units التحديث، وتحويل `DHOW_IMAGE` لـ digest، وسؤال السياسة والنافذة |
| **الـ runner والبروتوكول** | `internal/runnersig` (الهوية والـ lease والـ features)، و`RunnerProtocolVersion` بيتقارن `!=` بالظبط في `apps/server/internal/Core/RunnerAuth/Gate.go:101` (والثوابت في `apps/server/internal/Config/Runner.go` و`apps/runner/internal/Config/Constants.go`)، و`"Jobs"."RequiredFeatures"` (ADR-0070) | **مفيش نافذة N-1 ولا تحديث ذاتي.** `grep -i update` في `apps/runner` مالقاش غير سطر واحد في `Executor/Finish.go` (مش تحديث). مفيش `Dhow-Protocol-Max` ولا `TargetVersion` |
| **الإعلانات الأمنية** | `SECURITY.md` و`SECURITY.en.md`: الإبلاغ عبر GitHub Security Advisories، 3 أيام للرد، وإفصاح عادةً خلال 90 يومًا، وسطر «لا توجد إصدارات منشورة بعد». `docs/security/kernel-advisories.md` (تنبيهات النواة) | جدول الإصدارات المدعومة، وعملية نشر إعلان من أولها لآخرها، وربط GHSA بحقل `Security` في الـ feed. **غير متحقق:** هل «Private vulnerability reporting» مفعّل في إعدادات الريبو (محتاج صلاحية Sabry) |
| **الاستقرار** | jobs ليلية: `demo.yml` و`chaos.yml` و`fuzz-nightly.yml` و`vm-test.yml` (أسبوعي) | `FuzzCloneUrl` وقع 3 مرات (`Plan/Status.md`، بند #171)، و`demo` كان أحمر على `main` من 2026-11-24 لحد إصلاح #171 (آخر تأكيد أخضر: مش متحقق منه في الكود، يتأكد من Actions) |

## توزيع مراحل `Upgrades-and-Help.md` بين M10 وM11 (افتراض لازم يتطابق مع `M10-Public-Beta.md`)

التوزيع ده اتطابق مع `M10-Public-Beta.md` يوم 2026-12-03: U3 بقى M10.1 هناك، ومفيش خلاف تاني بين الخطتين.

| المرحلة | الحالة | المكان | ملاحظة |
|---|---|---|---|
| U1 hook الـ migrations | اتعمل (#85) | — | |
| U2 توافق الـ schema | اتعمل (#90) | — | |
| U3 اختبار الترقية في CI | **لسه** | **M10.1** | الخطة الأصلية قالت «الآن لحد M5» ولسه ماتعملش. U7 (M10) معتمد عليه (بوابة `release.yml`)، فبيبدأ النهارده [سؤال 1](#سؤال-1) |
| U4 الـ backfills | اتعمل (#92) | — | |
| U5 النسخ الاحتياطي | لسه | M9 | U9 معتمد عليه. لو M9 ما خلّصوش، M10 واقف |
| U6 المساعدة جوه التطبيق | اتعمل | M7 | `/about` و`doctor` (#134)، و`Fix` (#129)، و«الجديد» والأسئلة الشائعة (#135) |
| U7 الـ releases والـ feed | لسه | M10 | |
| U8 فحص التحديثات والسياسة | لسه | M10 | |
| U9 الـ updater وزرار «حدّث الآن» والرجوع | لسه | M10 | |
| **U10 الأوتوماتيك والنافذة وCompose** | لسه | **M11.3 وM11.4** | |
| **U11 نافذة الـ runner وتحديثه** | لسه | **M11.2 وM11.5** | اتقسم: النافذة والبروتوكول من غير helper، وبعدين التحديث الذاتي |
| U12 عقود الإعدادات والـ API و`.dhow.yml` | لسه | M10 | M11 بيعتمد عليها في ضمان N وN-1 |

## مش في M11
- **كل اللي ADR-0068 أجّله لبعد أول نسخة:** SELinux enforcing، وKubernetes وHelm وتحديثهم، وgVisor، وBitbucket، وStatic/CDN/SFTP، والمحرر المرئي، وTeams وWhatsApp، وM8 (النسخ التجارية)، ومكوّن GitLab CI، وM5.8 (OIDC للأحمال).
- **ترقية أكتر من instance بالتدريج (rolling) أوتوماتيك:** مع HA في M8. في M11 لو فيه instance تانية، التثبيت الأوتوماتيك والزرار بيقفوا والإشعار بيشرح الترقية اليدوي (`Upgrades-and-Help.md` القسم 2).
- **تحديث PostgreSQL نفسه** وصورته في Compose: بره داو (الـ preflight بيتأكد إنه 18).
- **الحزمة الموقّعة للشبكات المعزولة:** `ee/` مع M8. المعزول = الفحص مقفول والترقية اليدوي بـ `get.sh` (موجود).
- **Compose اليدوي بالـ Docker socket sidecar:** مرفوض بقرار Sabry (إشعار بس).
- **مراجعة خارجية مدفوعة للـ updater:** ضد «كله ببلاش» ([سؤال 6](#سؤال-6)).
- **أي telemetry:** مش هتتعمل.
- **تغيير أي قرار في ADR-0077:** مفتوح بس لسبب جديد.

## المراحل الفرعية

كل مرحلة PR واحد. كل PR: `make check` أخضر محليًا، وتشغيل يدوي للـ workflow على الـ branch للتغيير الخطير (ADR-0119)، واختبارات سلبية لكل مسار أمني، ويحدّث `Plan/Progress/` و`Plan/Status.md`، وADR في أول المرحلة، والوثائق بالنسختين (`make docs-check`). المراحل اللي بتلمس الـ updater أو الـ feed أو الـ runner helper عليها **مراجعة أمنية مستقلة إجبارية** قبل الدمج (قاعدة `Upgrades-and-Help.md`). أي نص بيقراه المستخدم بالعربي المبسّط (ADR-0062).

### M11.1: اختبار الترقية في CI (U3): اتنقل لـ M10.1
- U3 بيتنفّذ مرة واحدة في [`M10-Public-Beta.md`](M10-Public-Beta.md) (M10.1)، لأن بوابة `release.yml` في M10.2 معتمدة عليه. التفاصيل والقبول هناك.
- الرقم M11.1 فاضل هنا عشان باقي الأرقام ما تتغيّرش. وM11.7 بيستخدم نفس الاختبار كبوابة لضمان N وN-1.

### M11.2: نافذة بروتوكول الـ runner N وN-1 (الجزء الأول من U11)
- **الحالة (2026-12-03):** اتعمل ([ADR-0126](ADR/0126-runner-protocol-window.md)): النافذة في السيرفر والـ runner، ومراجعة أمنية مستقلة وإصلاحاتها (`Plan/M9-Findings.md`). **اتنقل لـ M11.5:** حقل `TargetVersion` في `Heartbeat`، وعرض «يحتاج تحديثًا» لكل runner في الواجهة، لأن السيرفر مابيخزّنش بروتوكول كل runner وده محتاج عمود جديد (migration).
- **الحجم:** M. **الاعتماد:** U2. **مش معتمد على M9 ولا M10، يبدأ النهارده.**
- **المحتوى:**
  - السيرفر بيقبل `Dhow-Protocol` من `{N, N-1}` بدل `!=` بالظبط (`Core/RunnerAuth/Gate.go:101`). الـ runner بيبعت `Dhow-Protocol-Max`، والسيرفر بيرد بـ `Dhow-Protocol-Selected` والـ runner بينزل للنسخة دي لو يعرفها. أقدم من N-1 بيفضل `RUNNER_UPGRADE_REQUIRED` بنص فيه النسخة المطلوبة.
  - `TargetVersion` حقل جديد في `Heartbeat` (إضافة بس، `make proto-lint` بيتأكد)، والواجهة بتعرض «يحتاج تحديثًا» والأمر المطلوب (`sudo dhow-runner update apply --version X` اللي هيتوصّل في M11.5، وفي الأثناء الأمر اليدوي بـ `get.sh --component runner`).
  - **الإثبات من غير بروتوكول 2:** الاختبار بيشغّل السيرفر والـ runner بنسخة بروتوكول مزيّفة (إعداد اختبار بس، مش env إنتاج) ويثبت N وN-1 وN-2 ([سؤال 3](#سؤال-3)).
  - `"RequiredFeatures"` (ADR-0070) هو طريق الميزات الجديدة، وده بيتكتب في الوثائق.
- **الملفات:** `apps/server/internal/Core/RunnerAuth/Gate.go` وـ`Config/Runner.go`، `apps/runner/internal/Client` و`Config/Constants.go`، `packages/proto/*` (+ `make gen`)، `apps/web/Src/Modules/Runners/*` وكتالوجات `Workspace/{Ar,En}.ts`، `docs/runner/*` بالنسختين، `docs/install/upgrades.md`.
- **قبول:**
  - runner بـ N-1 بياخد jobs، وبـ N-2 بياخد `RUNNER_UPGRADE_REQUIRED` والواجهة بتقول الأمر.
  - runner أحدث من السيرفر بيقدر ينزل للنسخة المشتركة، ولو مفيش مشتركة بيقف برسالة واضحة.
  - مفيش تغيير في سلوك runner بنفس النسخة (كل اختبارات `apps/runner` و`RunnerAuth` الحالية بتعدّي من غير تعديل).
  - `buf breaking` أخضر.
- **التحقق:** `go test -race -count=1 ./apps/server/internal/Core/RunnerAuth/... ./apps/runner/...` و`make proto-lint` و`make gen && git diff --exit-code` و`make test-runner`، وفي الواجهة `pnpm lint` و`pnpm typecheck` و`pnpm test` و`pnpm size`، و`make docs-check` و`make check`، وتشغيل يدوي لـ `chaos` على الـ branch.
- **مراجعة أمنية:** إجبارية (بوابة هوية الـ runner).

### M11.3: التثبيت الأوتوماتيك للتحديث الأمني في النافذة (U10 الجزء الأول)
- **الحجم:** L. **الاعتماد:** M10 (U8 وU9: الفحص والسياسة و`internal/updater` والـ units). **مش بيبدأ قبل M10.**
- **المحتوى:**
  - النافذة (أيام وساعة ومدة ومنطقة IANA) وحساب «جوه النافذة» بالتوقيت الصيفي، والتأجيل مرة واحدة لحد 7 أيام بخطوة تانية، والـ quiesce (السيرفر بيبطّل يبدأ خطوات `mutating` ويستنى الشغّال لحد 15 دقيقة، وبعد 3 نوافذ مأجّلة إشعار عاجل).
  - المسار الأوتوماتيك: `Policy = security` (الافتراضي) بيثبّت patch الأمني بس (patch فيه `Security.Severity` من `low` لفوق وexpand migrations بس، من غير إعداد إجباري ولا رفع بروتوكول). `all` بيثبّت patch وminor، والـ major عمره ما بيتثبّت أوتوماتيك (قرار 14).
  - `RequiresFrom` والخطوات المتعددة، وانتظار الـ backfills بين الخطوات.
  - `CriticalOutsideWindow` (مقفول افتراضيًا).
  - الحماية من أكتر من instance (`"ServerInstances"`)، وإيقاف التثبيت لو الـ feed `FEED_EXPIRED` (fail closed).
  - نسخة رجعنا منها بتتعلّم «فشلت على الجهاز ده» وماتتجرّبش تاني.
  - **اختبار الخروج:** على VM بـ systemd حقيقي، feed اختبار فيه patch أمني بنسخة هتفشل في فحص الصحة: بيتثبّت في النافذة، بيفشل `/health/ready`، بيرجع لوحده للـ binary القديم، والـ audit `system.update.rolled_back` والإشعار فيهم السبب والخطوة.
- **الملفات:** `apps/server/internal/Modules/Updates/*` (النافذة والقرار)، `internal/updater/*` (الـ quiesce وانتظار الـ backfill)، `apps/web/Src/Modules/System/*` (السياسة والنافذة والتأجيل)، `docs/install/upgrades.md` و`docs/install/updates.md` بالنسختين.
- **قبول (`Upgrades-and-Help.md` U10):**
  - patch أمني بيتثبّت جوه النافذة بس، بساعة وهمية حوالين الحدود والمنطقة الزمنية وتغيير التوقيت الصيفي (اليوم اللي الساعة فيه بتتكرر واللي بتتشال).
  - النشر الشغّال بيأجّل، والسيرفر بيرجع يقبل الخطوات بعد التأجيل.
  - patch فيه migration `contract` مش بيتعلّم أمني ومش بيتثبّت أوتوماتيك.
  - `Policy = notify` مابيثبّتش حاجة، و`Check = off` صفر اتصالات.
  - E2E: التحديث الأمني اللي بيفشل صحته بيرجع، **ودي شرط خروج M11**.
- **التحقق:** `go test -race -count=1 ./internal/updater/... ./apps/server/internal/Modules/Updates/...` و`make updater-e2e` (أمر M10، **غير موجود لسه**، يتأكد من اسمه في خطة M10) و`make gen && git diff --exit-code` و`make check`.
- **مراجعة أمنية:** إجبارية.

### M11.4: محدّث Docker Compose (U10 الجزء التاني)
- **الحجم:** L. **الاعتماد:** M10 (U9). **بيتبني بالتوازي مع M11.3 وM11.5.**
- **المحتوى:**
  - helper على الـ host (مش جوه container) للتنصيب بالـ installer: الـ swap هو تغيير `DHOW_IMAGE` لـ `ghcr.io/khaymah/dhow@sha256:<digest>` في `.env` بـ rename ذرّي، وباقي السطور والكومنتات زي ما هي، و`docker compose up -d dhow` بـ argv، وفحص الصحة والرجوع للـ digest القديم بنفس الـ journal.
  - الـ installer بيركّب الـ units ومفتاح النسخ الاحتياطي ويسأل عن السياسة والنافذة (ملف الإجابات بيتحترم).
  - Compose اليدوي (من غير units): إشعار بس، والصفحة بتعرض الأوامر بالـ digest بالظبط.
  - **تغيير في `deploy/compose/compose.yaml`:** الافتراضي بيفضل tag، بس الـ installer بيكتب digest.
  - مفيش Docker socket جوه أي container، واختبار بيثبت ده على ملف الـ Compose.
- **الملفات:** `internal/updater/compose/*` (جديد)، `internal/installer/*` وـ`apps/server/internal/Core/Installer/*` (تركيب الـ units)، `deploy/compose/*`، `docs/install/compose.md` بالنسختين.
- **قبول:**
  - `.env` فيه سطور زيادة وكومنتات بيفضل زي ما هو إلا `DHOW_IMAGE`.
  - `.env` من غير `DHOW_IMAGE` أو متعدّل بشكل مش مفهوم: إشعار بس و`doctor` بيقول السبب.
  - E2E على Docker حقيقي: patch أمني بيتثبّت، وصورة بتفشل صحتها بترجّع الـ digest القديم، والـ audit والإشعار بيقولوا ليه.
  - `kill -9` للـ helper في كل خطوة بيخلّص على الجديد أو القديم من غير حالة في النص.
- **التحقق:** `go test -race -count=1 ./internal/updater/... ./internal/installer/...` و`make updater-e2e` لـ Compose و`make smoke` و`make check`.
- **مراجعة أمنية:** إجبارية.

### M11.5: تحديث الـ runner لنفسه (U11 الجزء التاني)
- **الحجم:** L. **الاعتماد:** M10 (U9) وM11.2. **بيتبني بالتوازي مع M11.3 وM11.4.**
- **المحتوى:**
  - الـ runner بيقرا `TargetVersion` من `Heartbeat` ويطبّق السياسة، وبيعمل drain (بيبطّل ياخد leases ويستنى الشغّال لحد أطول timeout أو 6 ساعات، ولو مخلصش تأجيل للنافذة اللي بعدها)، وبيكتب `/var/lib/dhow-runner/update/request.json`.
  - `dhow-runner-update.path` و`dhow-runner-update.service` (root، oneshot) على نفس `internal/updater` ونفس الـ journal.
  - التنزيل من السيرفر كـ mirror (`/runner-api/updates/{version}/{file}`)، والـ helper بيتحقق من TUF والطول والـ sha256 بنفسه. السيرفر مخزن بس.
  - بعد الـ swap الـ runner الجديد لازم يعمل `Authenticate` وينجح في دقيقتين وإلا رجوع للـ binary القديم. الهوية المشفّرة بـ `systemd-creds` ما بتتغيّرش.
  - `dhow-runner update apply|status|rollback` في الـ CLI، وـ`dhow-runner doctor` بيقول لو الـ helper مش متركّب.
  - سياسة `notify`: الواجهة بتعرض الأمر لكل runner.
- **الملفات:** `apps/runner/internal/Update/*` (جديد)، `deploy/systemd/dhow-runner-update.{path,service}`، `internal/installer/*` (تركيب الـ units مع `dhow-runner install`)، `apps/server/internal/Modules/Runners/*` وـ`Core/RunnerAuth` (الـ mirror)، `apps/web/Src/Modules/Runners/*`، `docs/runner/*` بالنسختين.
- **قبول:**
  - التحديث مابيقطعش job شغّال (E2E: job طويل شغّال أثناء الطلب).
  - سيرفر مخترَق بيبعت `TargetVersion` أقدم أو مش موقّع أو أرشيف مبدّل: الـ helper بيرفض ومفيش تغيير.
  - الهوية المشفّرة شغّالة بعد التحديث، وrunner بيفشل `Authenticate` بعد التحديث بيرجع للقديم.
  - `kill -9` للـ helper في كل خطوة وإعادة تشغيل: الـ runner يا على الجديد يا على القديم.
- **التحقق:** `go test -race -count=1 ./apps/runner/... ./internal/updater/...` و`make runner-isolation` و`make runner-chaos` و`make vm-test` (أمر موجود، تحديث الـ runner على VM) و`make proto-lint` و`make check`.
- **مراجعة أمنية:** إجبارية.

### M11.6: الإصدارات الموقّعة والإعلانات الأمنية
- **الحجم:** M. **الاعتماد:** الجزء أ مفيش (يبدأ النهارده)، والجزء ب بعد U7 (M10).
- **الجزء أ (من غير M10):**
  - `docs/security/verify-release.md` بالنسختين: التحقق اليدوي من الصورة (`cosign verify`) ومن `SHA256SUMS` (`cosign verify-blob --bundle`) ومن SBOM وprovenance، بنفس هوية الـ workflow اللي في `get.sh` (`release.yml@refs/tags/v`).
  - `SECURITY.md` و`SECURITY.en.md`: جدول الإصدارات المدعومة (آخر minor بس لحد 3 شهور بعد GA، قرار 9 في `Upgrades-and-Help.md`) بدل سطر «لا توجد إصدارات».
  - `docs/security/advisories.md` بالنسختين: خطوات إعلان: GHSA مسوّدة خاصة، وfix في fork خاص، وrelease patch، ونشر الـ GHSA بعد ما الإصدار يطلع، وembargo (الـ feed بيقول الخطورة من غير تفاصيل لحد الإعلان).
  - قالب issue/PR `security-release` في `.github/` (قايمة فحص للإصدار الأمني).
- **الجزء ب (بعد U7):**
  - بوابة في `release.yml` (جنب بوابات U7): release عليه label `security` لازم `Security.Advisories` فيه أرقام GHSA موجودة، وإلا يفشل (إلا في embargo بقايمة فاضية بتأكيد صريح).
  - بروفة إعلان كاملة على fork أو tag `-rc`: advisory وهمي ← patch rc ← feed بخطورة ← إشعار وإيميل للمالك ← تثبيت أوتوماتيك في E2E (M11.7).
  - ([سؤال 4](#سؤال-4)) لو `DHOW_ACTION_DEPLOY_KEY` مش موجود، `mirror-action` بيفشل الـ release المستقر (حاليًا notice بس، سطر 597).
- **الملفات:** `docs/security/*`، `SECURITY.md` و`SECURITY.en.md`، `.github/ISSUE_TEMPLATE` أو `.github/PULL_REQUEST_TEMPLATE` (**غير متحقق** من وجودهم، يتراجعوا)، `.github/workflows/release.yml`، `docs/install/README.md` (رابط).
- **قبول:**
  - كل أمر في `verify-release.md` اتجرّب على أرشيف وصورة حقيقيين (من release الـ rc) ونجح، وأرشيف متبدّل فشل.
  - `make docs-check` أخضر، والـ hook العربي المبسّط عدّى.
  - الجزء ب: release أمني من غير GHSA بيفشل، ومعاه بيعدّي.
- **التحقق:** `make lint-actions` و`make docs-check` و`make check`، والجزء ب بتشغيل `release.yml` على tag `-rc` في fork.
- **مراجعة أمنية:** للجزء ب بس.

### M11.7: إثبات ضمانات الترقية وإغلاق الأمان (شرط الخروج)
- **الحجم:** L. **الاعتماد:** M11.3 وM11.4 وM11.5 وM11.6، وM10 كاملة.
- **المحتوى:**
  - **`deploy/ga-demo/run.sh` وjob `ga-demo`** في `.github/workflows/demo.yml` (نمط `m5-demo` لـ `m7-demo`، ومنطقة في `demo-areas.sh`)، ليلي، بيجمع في مكان واحد شرط الخلاص بتاع `Upgrades-and-Help.md`:
    - binary وCompose على النسخة N-1: patch أمني موقّع بيتثبّت لوحده جوه النافذة بنسخة احتياطية قبله.
    - نفس الاختبار بنسخة فحص صحتها بتفشل: رجوع أوتوماتيك، والـ audit والإشعار.
    - `kill -9` للـ helper وقطع الكهربا في كل خطوة من الـ swap.
    - feed مزوّر أو قديم (replay) أو منتهي أو بنسخة أقدم: مرفوض ومفيش تغيير.
    - `DHOW_UPDATE_CHECK=off`: صفر اتصالات خارجية.
    - runner بـ N-1 وتحديثه لنفسه أثناء job.
  - **مصفوفة N-1 بـ tags حقيقية:** أول ما يبقى فيه tag (الـ rc) `make upgrade-test` بيقارن بآخر tag وبالـ tag اللي قبله، وبتبقى بوابة في `release.yml` (الـ release مايكملش لو أخضر مش على نفس الـ commit).
  - **الـ binary بتاع الاختبار ماينفعش يطلع للإنتاج:** الاختبار محتاج root للـ feed بتاع الاختبار وبناء بنسخة بتفشل صحتها، وده بيتبني بـ build tag (نمط `dhowtest` في `Makefile:311`). وبوابة في `release.yml` بتفشل لو `go version -m` على أي أرشيف release فيه tag من دول.
  - **§16 في `docs/security-model.md`** بالنسختين: مراجعة تهديدات الـ updater والـ feed والنسخ الاحتياطية والـ runner helper، بكل صف ومعاه مسار اختباره، من جدول التهديدات في `Upgrades-and-Help.md`، والمخاطر المقبولة (مفتاح targets لوحده كفاية، قرار 3).
  - **fuzz:** `releases/<v>.json` وـ`request.json` وـ`status.json` وصيغة النسخة الاحتياطية في `make fuzz-list` (الليلي بيقراها).
  - فحص التسريب: سر في النسخة الاحتياطية أو الـ journal أو `status.json` أو الـ audit أو الإشعار، بنمط `internal/leaksweep`.
- **الملفات:** `deploy/ga-demo/*`، `.github/workflows/demo.yml`، `deploy/ci/demo-areas.sh`، `Makefile`، `internal/leaksweep/*`، `docs/security-model.md` بالنسختين، `.github/workflows/release.yml`.
- **قبول:**
  - `deploy/ga-demo/run.sh` أخضر في الـ CI على `main` وفي تشغيل يدوي.
  - **شرط خروج M11 (من `docs/roadmap.md`):** تحديث أمني بيفشل فحص الصحة بيرجع لوحده في E2E، وبينجح على binary وCompose.
  - كل صف في §16 ليه اختبار بيشير له.
- **التحقق:** `make updater-e2e` و`make upgrade-test` و`make runner-chaos` و`make fuzz-list` و`make lint-actions` و`make docs-check` و`make check`، وتشغيل يدوي لـ `demo` على الـ branch.
- **مراجعة أمنية:** إجبارية، **ومعاها مراجعة للـ updater والـ feed كاملين** ([سؤال 6](#سؤال-6)).

### M11.8: إغلاق الاستقرار وتجهيز الـ tag
- **الحجم:** S (كود قليل، شغل متابعة كتير). **الاعتماد:** M11.7 وقايمة GA.
- **المحتوى:**
  - فرز بنود «بنود مفتوحة اتأجلت» في `Plan/Status.md`: كل بند يبقى إصلاح أو «مقبول» (ADR بسبب) أو «بعد أول نسخة» (في `docs/roadmap.md`). لازم يتقفل قبل الـ tag: `FuzzCloneUrl` الليلي، وبوابة الدور لشرائح `secret-edit-*` و`variable-edit-*` و`registry-edit-*`، وتنضيف `"RunnerSessions"`، وبند cache الـ forks، وبنود الـ sandbox بعد ADR-0056.
  - `docs/releases/1.0.0.md` و`docs/en/releases/1.0.0.md` بالعناوين الثابتة (مولّد المساعدة `pnpm gen:help` بيقراهم).
  - تحديث `README.md` و`README.en.md` و`docs/roadmap.md` بالنسختين (M11 خلصت) و`Plan/Status.md`.
  - تحضير الـ tag: `v1.0.0-rc.1` ثم `v1.0.0` ([سؤال 5](#سؤال-5)).
- **قبول:** قايمة GA تحت كلها متعلّمة، وكل jobs ليلية (`demo` و`chaos` و`fuzz-nightly` و`vm-test`) خضرا 7 أيام ورا بعض على `main`.
- **التحقق:** `make check` والواجهة (`pnpm lint` و`pnpm typecheck` و`pnpm test` و`pnpm build` و`pnpm size`) و`make docs-check`.

## الترتيب والتوازي

```
النهارده (من غير M9 ولا M10):   M10.1 (U3) ─┐
                                 M11.2      ─┼─► (M11.2 يفتح M11.5)
                                 M11.6 جزء أ ┘

بعد M10 (U7 وU8 وU9):           M11.3 ──┐
                                 M11.4 ──┼──► M11.6 جزء ب ──► M11.7 ──► M11.8 ──► tag GA
                                 M11.5 ──┘
```

**اللي يتبني بالتوازي (agents منفصلين من غير ما يلمسوا نفس الملفات):**

| المجموعة | المراحل | ليه مش بيتعاركوا |
|---|---|---|
| **النهارده** | M10.1 وM11.2 وM11.6 جزء أ | `deploy/upgrade-test` و`ci.yml` (M10.1)، و`Core/RunnerAuth` والـ proto والـ runner (M11.2)، و`docs/security` وـ`SECURITY.md` (M11.6أ). تقاطع واحد: `docs/install/upgrades.md` (M11.2) و`Makefile` (M10.1)، تعديلات صغيرة في أقسام مختلفة |
| **بعد M10** | M11.3 وM11.4 وM11.5 | `Modules/Updates` والنافذة (M11.3)، و`internal/updater/compose` والـ installer وـ`deploy/compose` (M11.4)، و`apps/runner` والـ units بتاعته (M11.5). **نقطة التقاء:** `internal/updater` من M10 (قراية بس) وسطر تسجيل في `dhow-server update apply`: الـ merge بالترتيب، والتاني بيعمل rebase |
| **تسلسل** | M11.6ب ثم M11.7 ثم M11.8 | كلهم بيلمسوا `release.yml` وـ`demo.yml` وـ`security-model.md` |

**المراحل اللي مش معتمدة على M9 ولا M10 وتبدأ النهارده** (اتأكدت: لا `internal/updater` ولا `internal/updatefeed` ولا `internal/backup` مطلوبين ليهم):
- **M10.1:** U3 معتمد على U2 بس، واتأكدت إن `SchemaFloor` (`00050_schema_floor_server_instances.sql`) و`migrate status` (`docs/install/upgrades.md`) موجودين.
- **M11.2:** معتمد على الـ proto والـ gate الحاليين. لازم تتنسّق مع M9 لو M9 بيلمس `Core/RunnerAuth` (مثلًا حدود الحمل: «بنود مفتوحة اتأجلت» في Status).
- **M11.6 جزء أ:** وثائق وقوالب بس.

**ملاحظة:** M10.1 لازم يخلص قبل ما M10 يوصل لـ U7 (بوابة `release.yml` معتمدة عليه). فهو عمليًا معطّل لـ M10 مش لـ M11 بس.

## قايمة إصدار GA (البوابة الأخيرة)

مفيش tag `v1.0.0` قبل ما كلهم يتعلّموا (مصدرهم `Plan/Status.md` و`Plan/Finish-To-GA.md`):

**الأمان والجودة**
- [ ] M9 خلصت: مفيش finding Critical أو High مفتوح، والمراجعة الخارجية لمسارات الدخول واختبار الاختراق الخارجي اتعملوا ونتيجتهم متقفلة.
- [ ] المراجعة الأمنية المستقلة لـ M11.3 وM11.4 وM11.5 وM11.7 اتعملت وكل Critical وHigh اتصلّح في نفس الـ PR.
- [ ] `deploy/ga-demo/run.sh` أخضر، وتحديث أمني بيفشل صحته بيرجع لوحده (شرط الخروج).
- [ ] jobs الليلية (`demo` و`chaos` و`fuzz-nightly` و`vm-test`) خضرا 7 أيام ورا بعض على `main`، و`FuzzCloneUrl` متقفل.
- [ ] `make check` أخضر على `main`، ومفيش PR Dependabot مفتوح فيه ثغرة (`dependency-review`).

**النطاق (ADR-0068)**
- [ ] M4.5 وM4.6 (GitHub App وGitLab) اتعملوا، أو ADR جديد من Sabry بيشيلهم من نطاق GA ([سؤال 2](#سؤال-2)). job `providers` في الـ CI حاليًا هيكل بس.
- [ ] خطوة `providers` اليدوية في GitHub (Environments ← `providers` على `main` بس وبـ reviewer، `Plan/Status.md` بند «خطوة يدوية لـ Sabry»).
- [ ] M10 خلصت (feed موقّع، وتحديث بزرار، وعقود التوافق).

**من M6 وM7 (لسه من Sabry)**
- [ ] تشغيل `deploy/m6-demo/run.sh` على VPS نضيف بـ Debian 13 (شرط إغلاق M6 الباقي، `Plan/Status.md` «بنود مفتوحة اتأجلت»).
- [ ] مستودع `Khaymah/dhow-action` والسر `DHOW_ACTION_DEPLOY_KEY` (شرط قبل أول tag، `Plan/Status.md` M6، وjob `mirror-action` في `release.yml`).
- [ ] توقيع `Plan/A11y-Manual-Checklist.md` (33 صفحة و18 تدفق بقارئ الشاشة بالعربي).
- [ ] مراجعة `Plan/M7-Arabic-Copy-Review.md`، ومراجعة النصوص العربية الجديدة من M10 وM11 (صفحات التحديثات والإشعارات).
- [ ] تشغيل «No AI attribution» يدوي مرة من Actions (`Plan/Finish-To-GA.md`).

**الإصدار**
- [ ] `v1.0.0-rc.1` اتنشر واتجرّبت منه الترقية للـ GA (أول tag-to-tag حقيقي).
- [ ] `release.yml` عدّى كامل على tag حقيقي: الصورة والأرشيفات موقّعة، والـ SBOM والـ provenance، و`verify-install`، وmirror الـ Action، وـ`targets.json` موقّع offline، والـ feed منشور على Pages.
- [ ] `docs/releases/1.0.0.md` بالنسختين، و`SECURITY.md` فيه جدول الإصدارات.
- [ ] قناة الإعلان الأمني متجرّبة (بروفة M11.6).

## الواقف على Sabry أو طرف خارجي

| البند | المطلوب بالظبط | من إمتى لازم | يأثّر على |
|---|---|---|---|
| **مفاتيح الـ feed (root وtargets)** | عملية الـ ceremony الأولى في M10 (USBين مشفّرين، Debian Live من غير شبكة، passphrase 7 كلمات diceware على ورقة في مكان تاني). والمفاتيح دي **هتتستخدم لتوقيع كل release بما فيهم `v1.0.0`** | قبل أول release في M10 | M11.7 وM11.8 والـ tag |
| **توقيع `targets.json` لكل release** | وقت توقيع بيده (boot من Debian Live، مقارنة الـ hashes من جهاز تاني) مع كل rc وGA وكل patch أمني بعدين | مع كل release | الـ tag، وسرعة الرد على ثغرة |
| **الـ tag نفسه** | إنشاء `v1.0.0-rc.1` ثم `v1.0.0` من واجهة GitHub (الـ proxy بيرفض رفع الـ tags، `Plan/Status.md`) | آخر M11.8 | الـ GA |
| **GitHub Pages ومسار الـ metadata** | تفعيل Pages بمصدر Actions، وحماية branch `tuf-metadata`، وـenvironment `release-feed` بـ secrets الـ snapshot والـ timestamp | M10 | الـ feed كله |
| **قناة الإعلان الأمني** | تفعيل Private vulnerability reporting في إعدادات الريبو (**غير متحقق إن كان مفعّل**)، وتأكيد إن Sabry هو اللي بينشر GHSA. ومفيش إيميل أمني لأن مفيش دومين ([سؤال 4](#سؤال-4)) | قبل M11.6 جزء ب | الإعلان والـ feed |
| **`Khaymah/dhow-action` والسر `DHOW_ACTION_DEPLOY_KEY`** | عمل المستودع، وتوليد مفتاح SSH، والعام يتحط deploy key بكتابة في `dhow-action`، والخاص يتحط secret في `Khaymah/dhow` | قبل أول tag | `mirror-action` |
| **حسابات اختبار GitHub وGitLab** | تطبيق GitHub App تجريبي ومنظمة اختبار، وحساب GitLab ومعاه token، وتفعيل `DHOW_PROVIDERS_ENABLED` | قبل M4.5 وM4.6 (ومنهم للـ GA) | نطاق GA |
| **VPS نضيف بـ Debian 13** | تشغيل `deploy/m6-demo/run.sh` عليه وتسجيل النتيجة | قبل الـ tag | شرط M6 |
| **توقيع قايمة الوصول اليدوية** ومراجعة النصوص العربية | وقت قارئ الشاشة بالعربي (51 صف) وقراية النصوص | قبل الـ tag | شرط M7 |
| **اختبار اختراق خارجي ومراجعة خارجية لمسارات الدخول** | طرف خارجي، من M9 | قبل أي إعلان عام | شرط ما بيتأجّلش |
| **قرار تغطية الـ updater بمراجعة** | [سؤال 6](#سؤال-6) | قبل M11.7 | الثقة في أخطر جزء |

## المخاطر

| الخطر | الأثر | التخفيف |
|---|---|---|
| **U9 (XL في M10) يتأخر أو M9 مايخلّصش U5** | M11.3 وM11.4 وM11.5 كلهم واقفين، وهم الثلاثة اللي بيخلّصوا شرط الخروج | M10.1 وM11.2 وM11.6أ بيمشوا وحدهم. لو U9 اتأخر، M11 يتأجّل مع M10 وما يتقلّصش. وقت M10 يتراجع في أول M11 |
| **`release.yml` عمره ما اشتغل على tag حقيقي** | أول tag يكتشف أعطال في الصورة أو التوقيع أو الـ mirror | tag `-rc` في M10 قبل GA، ومراجعة الـ workflow مع M11.6 |
| **الـ updater = أخطر حتة** (root وكود بيتثبّت) | ثغرة فيه تثبّت كود خبيث على كل الأجهزة | مراجعة مستقلة، وfuzz، وفحص التسريب، وقاعدة «السيرفر بيقرر والـ helper بيتحقق» (ADR-0077 قرار 1). الاختراق مفتاح targets لوحده كفاية (مقبول بقرار Sabry) ومعاه job المراقبة |
| **اختبار E2E محتاج root بتاع feed تجريبي** | build tag بيتسرّب لـ release | بوابة `go version -m` في `release.yml` (M11.7) |
| **مفتاح targets على جهاز واحد، وSabry هو الاعتماد الوحيد** | أي أسبوع غياب = مفيش patch أمني | الـ USB الاحتياطي في مكان تاني، وCriticalOutsideWindow، ومكتوب في `release-keys.md`. ده ثمن «كله ببلاش» |
| **الـ CI على `main` بس (ADR-0119)** | عطل في M10.1 أو M11.7 بيبان بعد الدمج | تشغيل يدوي على الـ branch لكل مرحلة هنا، وأي أحمر على `main` بيتصلّح قبل أي شغل |
| **نافذة N وN-1 مش مجرّبة على بروتوكول حقيقي (الرقم دلوقتي 1)** | أول مرة يتغيّر البروتوكول فعلًا بتكتشف عيوب النافذة | الاختبار بنسخة مزيّفة ([سؤال 3](#سؤال-3)) |
| **تأجيل التحديث بسبب شغل طويل** | patch أمني مفتوح أسابيع | 3 نوافذ بتتحوّل لإشعار عاجل «محتاج تدخّل»، والإيميل للمالك |
| **ساعة الجهاز غلط** | metadata منتهية أو مرفوضة | finding في `doctor` والأوتوماتيك بيقف (fail closed) |
| **Fedora وSELinux وKubernetes** | مستخدمين بيحاولوا يثبّتوا بره النطاق | مكتوب في README ووثائق التنصيب إن أول نسخة Debian وUbuntu بس |

## إجابات Sabry (2026-12-03)

| السؤال | الإجابة | ملاحظة |
|---|---|---|
| 1 U3 يبدأ إمتى | **أ (بالتوصية)** | دلوقتي، كـ M10.1 |
| 2 GitHub App وGitLab في GA | **أ** | Sabry بيجهّز الحسابات ([`Provider-Test-Accounts.md`](Provider-Test-Accounts.md)) |
| 3 نافذة بروتوكول الـ runner | **أ (بالتوصية)** | النافذة بتتبني وتتثبت بنسخة مزيّفة، وGA على بروتوكول 1 |
| 4 قناة الإعلان الأمني | **أ (بالتوصية)** | GHSA وحقل `Security` في الـ feed |
| 5 مسار الـ tag | **أ (بالتوصية)** | `v1.0.0-rc.1` ثم أسبوع أخضر ثم `v1.0.0` |
| 6 مراجعة الـ updater والـ feed | **أ** | داخلية مستقلة إجبارية ([ADR-0120](ADR/0120-internal-security-review-only.md)) |
| 7 ترتيب M11.3 وM11.4 وM11.5 | **أ** | بالتوازي (طلب Sabry الأصلي) |

«بالتوصية»: Sabry طلب يتسأل في اللي محتاجه منه بس، فالقرارات التقنية اتاخدت بتوصية الخطة. تتغيّر بطلب منه. الأسئلة تحت متسابة للمرجع.

## أسئلة لـ Sabry

<a id="سؤال-1"></a>
**1. U3 (اختبار الترقية في CI، بيتنفّذ كـ M10.1) يبدأ إمتى؟**

| الخيار | المقايضة |
|---|---|
| **أ. النهارده، قبل M9 وM10 (التوصية)** | بيخلّي كل migration من دلوقتي متراجع بتشغيل فعلي، وU7 (M10) بيلاقي البوابة جاهزة. الثمن: ساعات شغل قبل M9 |
| ب. في آخر M10 أو في M11 | M9 وM10 بيدخلوا migrations من غير تشغيل فعلي، واكتشاف كسر بيطلع متأخر |
| ج. في M10 مع U7 | نفس النتيجة مع U7 في PR أكبر |

**التوصية: أ.** U3 مش معتمد على حاجة، وهو أصلًا متأخر من الخطة الأصلية، وM10 معتمد عليه.

<a id="سؤال-2"></a>
**2. GitHub App وGitLab (M4.5 وM4.6) داخلين في GA؟**

| الخيار | المقايضة |
|---|---|
| **أ. داخلين، وحسابات الاختبار تتوفر الآن (التوصية)** | ADR-0068 بيقول كده. الثمن: GA مستني حسابات منك |
| ب. GA بـ Git عام (deploy key وwebhook) بس، والاتنين في 1.1 | GA أسرع بدرجة. الثمن: ADR جديد يعدّل ADR-0068، ومين بيستخدم GitHub بيشتغل بـ webhook يدوي |

**التوصية: أ.** القرار بتاعك أصلًا، والشغل الباقي محتاج حسابات منك بس. لو ما اتوفرتش قبل M10، نرجع للسؤال بـ ADR.

<a id="سؤال-3"></a>
**3. نافذة بروتوكول الـ runner N وN-1 والرقم الحالي 1 بس:**

| الخيار | المقايضة |
|---|---|
| **أ. نبني النافذة ونثبتها بنسخة مزيّفة في الاختبار، ونطلّع GA على 1 (التوصية)** | من غير تغيير بروتوكول مصطنع. الثمن: النافذة ما اتجرّبتش على تغيير حقيقي |
| ب. نرفع البروتوكول لـ 2 قبل GA بتغيير بسيط حقيقي | بنجرّبها بجد. الثمن: تغيير في عقد الـ runner بدون حاجة منتجية، وخطر على M9 |
| ج. من غير نافذة، runner وسيرفر بنفس النسخة بس | أبسط. الثمن: كل ترقية للسيرفر بتوقّف الـ runners لحد ما يتحدّثوا، وبيكسر وعد «النسخة الحالية مع السابقة» |

**التوصية: أ.**

<a id="سؤال-4"></a>
**4. قناة الإعلان الأمني:**

| الخيار | المقايضة |
|---|---|
| **أ. GHSA فقط (إبلاغ خاص ونشر GHSA) وحقل `Security` في الـ feed وصفحة `advisories.md`، والـ release المستقر بيفشل لو `DHOW_ACTION_DEPLOY_KEY` مش موجود (التوصية)** | ببلاش، ومفيش حاجة تتصان. الثمن: الناس تتابع الريبو أو الـ feed |
| ب. أ + ملف Atom على Pages بآخر الإعلانات | ببلاش، بيتتابع بقارئ RSS. الثمن: شغل زيادة وـ job إضافي |
| ج. إيميل أمني أو قايمة بريدية | أوضح للمستخدمين. الثمن: محتاج دومين وخدمة، وده ضد «كله ببلاش» |

**التوصية: أ.** وـ`mirror-action` يفشل على الإصدار المستقر بس (rc وbeta يفضلوا notice).

<a id="سؤال-5"></a>
**5. مسار الـ tag:**

| الخيار | المقايضة |
|---|---|
| **أ. `v1.0.0-rc.1` ثم أسبوع على `main` بالـ jobs الليلية خضرا، ثم `v1.0.0` (التوصية)** | أول tag-to-tag حقيقي بيجرّب `upgrade-test` والـ updater على نسخة موقّعة فعلًا. الثمن: أسبوع |
| ب. `v1.0.0` على طول بعد M11.8 | أسرع. الثمن: أول tag بيطلع من غير تجربة للـ release workflow كامل |

**التوصية: أ.** لأن `release.yml` عمره ما اشتغل على tag، وبيتجرّب في الـ rc بتاع M10 كمان. لو M10 طلّع rc بالفعل (`v0.9.0-rc.1` في U7) بنكتفي بيه ونروح مباشرة لـ `v1.0.0-rc.1` كـ rc للـ GA.

<a id="سؤال-6"></a>
**6. مراجعة الـ updater والـ feed (أخطر حتة) قبل GA:**

| الخيار | المقايضة |
|---|---|
| **أ. مراجعة مستقلة داخلية إجبارية + fuzz + فحص تسريب + طلب مراجعة من المجتمع في البيتا (التوصية)** | ببلاش. الثمن: مفيش عين خارجية متخصصة، واختبار الاختراق الخارجي بتاع M9 غالبًا قبل ما الـ updater يتبني فمش هيغطيه |
| ب. اختبار اختراق خارجي مركّز على الـ updater والـ feed | أقوى ضمان. الثمن: فلوس، وضد «كله ببلاش»، ومحتاج استثناء بـ ADR |
| ج. نخلّي الأوتوماتيك مقفول افتراضيًا (`notify`) في GA ونفتحه بعد مراجعة خارجية | أمان أعلى لأول مرة. الثمن: بيكسر قرار Sabry يوم 2026-11-02 (الأمني أوتوماتيك افتراضيًا) |

**التوصية: أ.** وتتكتب في ADR كمخاطرة مقبولة، مع ضم الـ updater للنطاق لو M9 لسه ماخلصتش الاختبار الخارجي.

<a id="سؤال-7"></a>
**7. ترتيب M11.3 وM11.4 وM11.5 على agents:**

| الخيار | المقايضة |
|---|---|
| **أ. التلاتة بالتوازي بعد M10 (التوصية)** | أسرع، والملفات مفصولة. الثمن: rebase على سطر تسجيل واحد في `dhow-server update apply`، وأعباء مراجعة أمنية تلاتة |
| ب. واحد ورا واحد | أبسط في المراجعة. الثمن: ضعف الوقت تقريبًا |

**التوصية: أ.** والمراجعات الأمنية بتتوازى برضه.

## ملاحظات على الطريقة
- كل مرحلة بتبدأ بـ ADR بقراراتها (الأرقام من `0121`، لأن `0120` اتاخد)، وأي قرار جديد ADR جديد مش تعديل (CLAUDE.md).
- الأسماء اللي مش متحقق منها وبتتأكد في أول كل مرحلة: `make updater-e2e` وبنية `internal/updater` (بتتحدد في M10)، وـ`deploy/smoke` وـ`deploy/e2e` كمساعدات للـ seed في M10.1.
- مفيش خدمة مدفوعة ولا جهاز بفلوس في أي مرحلة (ADR-0077)، فكل اختبار VM بـ QEMU/KVM على runners GitHub المجانية زي `vm-test.yml`.
