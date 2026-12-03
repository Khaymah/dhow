# ADR-0125: اختبار الترقية في الـ CI (U3)

- **الحالة:** مقبول.
- **التاريخ:** 2026-12-03
- **بيكمّل:** [ADR-0077](0077-upgrades-migrations-and-update-policy.md) (سياسة الترقية والـ `SchemaFloor` والرمز `78`)، وبيعدّل اختيار الـ base في U3 (`Plan/Upgrades-and-Help.md`) بسبب [ADR-0119](0119-ci-runs-on-main-only.md).

## السياق
U3 اتكتب قبل ما الـ CI يبقى على `main` بس، وكان بيفترض job على كل PR وإن الـ base هو merge-base مع `main`. وM10.2 (بوابة `release.yml`) محتاجة اختبار ترقية أخضر على نفس الـ commit.

الوضع قبل القرار:
- مفيش `deploy/upgrade-test`. وقاعدة expand/contract بتتفحص على مستوى الـ SQL بس (`Compat_test.go`)، يعني ماحدش بيشغّل binary قديم على schema جديد.
- مفيش tag لحد دلوقتي، فمفيش «آخر إصدار» نقارن بيه.
- الدمج squash، فـ `HEAD^1` على `main` هو الحالة قبل تغيير الـ PR.
- المساعدات الموجودة (`deploy/dev/lib/stack-api.sh` و`deploy/smoke/totp`) مربوطة بـ `docker compose` في بعض الدوال بس، و`api` و`json_field` و`create_job` و`wait_job` و`online` تتستخدم زي ما هي.

## القرار
1. **`deploy/upgrade-test/run.sh` و`make upgrade-test`** بيبنوا الـ base والـ head ويشغّلوهم على PostgreSQL 18 في 4 خطوات:
   1. الـ base بيقوم على قاعدة فاضية، وبالـ API: owner ومؤسسة ومشروع وبيئة وثلاث أسرار (مؤسسة ومشروع وبيئة) وهدف نشر وrunner وjob بـ logs، ومعاهم تفعيل TOTP للـ owner.
   2. الـ head بيقوم ويطبّق الـ migrations. لازم عدد الصفوف يفضل زي ما هو (`SELECT count(*)` على الجداول الأساسية)، وكل حاجة ظاهرة بالـ API، وسر TOTP المختوم بيتفتح عند الدخول (الخطوة التانية بعد الباسورد)، و`dhow-server keys status` مافيهوش مفاتيح بيانات مش مقروءة، وjob جديد بينجح.
   3. الـ base تاني على الـ schema الجديد: ready وsmoke (دخول بـ recovery code وقراءة وكتابة). لو الـ `SchemaFloor` في القاعدة أعلى من إصدار الـ base لازم يقف بالرمز `78`، وده بيعدّي كـ «متوقع». غير كده 78 يبقى فشل.
   4. `pg_dump` عادي (مأخوذ بعد الخطوة 2) بيتسترجع في قاعدة تانية، والـ base بيقوم عليها بنفس الفحص (والمفتاح السري والـ keyring نفسهم، لأن U5 مش موجود).
2. **اختيار الـ base**، بالترتيب: `DHOW_UPGRADE_BASE` لو متحدد، وبعدين آخر tag `v*`، وبعدين `HEAD^1` لما `HEAD` هو `main` (أو `GITHUB_REF=refs/heads/main`)، وبعدين merge-base مع `main` في التشغيل اليدوي على branch. لحد ما فيه tag مفيش مقارنة بـ tag. لو الـ base طلع هو `HEAD` نفسه بنرجع لـ `HEAD^1`. مقارنة «آخر tag واللي قبله» قبل الـ release بتتضاف في M10.2 لأنها بتشتغل في `release.yml` بس.
3. **الـ base بيتبني من `git archive` للـ commit** (مش من الشجرة الشغالة)، والـ head من الشجرة الشغالة، فالتشغيل المحلي بيختبر اللي لسه ماتعملوش commit. الاتنين بـ `CGO_ENABLED=0`، وإصدار الـ base بيتحط بـ `-ldflags` (الـ tag من غير `v` لو الـ base tag، وإلا `0.0.1-upgrade-base`) عشان فحص الـ floor يتنفّذ بجد: من غير إصدار بيبان كـ `dev` والـ `DHOW_DEV=true` بيخليه يشتغل على أي schema. والـ runner بيتبني من الـ base بـ `-tags dhowtest` (الـ driver الوهمي)، فشغله على الـ head هو حالة «runner أقدم من السيرفر».
4. **السيرفرات بتشتغل كـ processes على الجهاز** على `127.0.0.1` ومنفذ `DHOW_UPGRADE_PORT` (18480)، من غير Docker للتطبيق نفسه، وPostgreSQL بس في حاوية: السكربت بيشغّل حاوية مؤقتة على منفذ حر، أو بيستخدم حاوية شغالة بـ `DHOW_UPGRADE_PG_CONTAINER`. أدوات `psql` و`pg_dump` بتتنفّذ جوه الحاوية بـ `docker exec`، فمحتاجناش client بنسخة 18 على الجهاز (الـ runner في GitHub عليه 16).
5. **فتح الأسرار:** الـ jobs اليدوية مابتقبلش `Secrets` (`NoSecrets`، كود `SECRETS_UNAVAILABLE`)، وأسرار المؤسسة والمشروع والبيئة write-only. فالدليل على إن الختم لسه بيتفتح هو سر TOTP (السيرفر بيفتحه عشان يتحقق من الكود)، و`keys status` (كل مفاتيح البيانات بتتفك بالـ keyring)، وعدّ `SecretVersions`. مافيش طريقة بالـ API تفتح قيمة سر بيئة من غير pipeline حقيقي، ومحدش بيحتاجها هنا.
6. **الاختبار السلبي** `deploy/upgrade-test/negative.sh` و`make upgrade-test-negative`: بيضيف migration من `testdata` لشجرة الـ head (`go build -overlay`، فالملف بيتضمّن في الـ `embed` من غير ما نلمس الـ repo، ورقمه `90001`) ويتأكد إن كل حالة بتتمسك في الخطوة الصح:
   - `drop-used-column.sql`: `DROP COLUMN "MaxUses"` من `"RunnerRegistrationTokens"`. بيفشّل الخطوة 3 (والرابعة).
   - `hide-seed.sql`: `UPDATE "Projects" SET "IsDeleted" = true`. بيفشّل الخطوة 2 (عدّ الصفوف).
   - `raise-floor.sql`: contract بـ `-- dhow:floor 99.0.0`. الخطوة 3 بتوقف بـ `78` والاختبار يعدّي.
   العمود اتاختار لأن الـ head في الاختبار هو نفس كود الـ base تقريبًا، فعمود بيقراه الاتنين كان هيفشّل الخطوة 2 مش 3. `MaxUses` بيتكتب بس لما حد يعمل registration token، والخطوة 3 هي أول مكان بيعمل ده بعد الترقية (الخطوة 2 مابتعملش). في إصدار حقيقي الـ head مابقاش بيستخدم العمود والـ base لسه بيستخدمه، والاتنين بيتكشفوا بنفس الطريقة.
7. **الـ CI:** job `upgrade` في آخر `ci.yml`، `push` على `main` و`workflow_dispatch` من غير `pull_request` ([ADR-0119](0119-ci-runs-on-main-only.md)). بيعمل `fetch-depth: 0` (للـ tags والـ merge-base)، وبيشغّل `shellcheck -x` و`make upgrade-test` و`make upgrade-test-negative`. وفي `deploy/ci/changed-areas.sh` منطقة `upgrade` (كل حدث غير `pull_request` بيرجّعها `true`، زي باقي المناطق).

## البدائل اللي اترفضت
- **صورة Docker لكل نسخة وCompose:** أبطأ بكتير، وبتخلّي الـ base مرتبط بـ Dockerfile بتاع وقته. الـ binaries على الجهاز كفاية لاختبار الـ schema والـ API.
- **استخدام `pg_dump` من الجهاز:** نسخة 16 على runner GitHub بترفض سيرفر 18.
- **عمود يستخدمه الـ head والـ base:** كان هيفشّل الخطوة 2 بدل 3 ويخفي إن الاختبار بيمسك الـ base القديم.
- **job على كل PR:** مرفوض بـ ADR-0119.
- **فحص الـ floor بسؤال الـ base نفسه (`migrate status`):** الاختبار كان هيصدّق الـ binary اللي بيختبره. المقارنة بين `SchemaFloor` وإصدار الـ base بتتعمل في السكربت بـ `sort -V`.

## التبعات
- **أي PR فيه migration بيتأخر بعد الدمج.** الاختبار بيشتغل على `main` أو يدويًا على الـ branch (Actions ← CI ← Run workflow). الـ PR اللي فيه migration أو تغيير في Config لازم يتشغّل عليه `make upgrade-test` محليًا قبل الدمج.
- **الاختبار بيكتشف الخطأ بين إصدارين متجاورين بس.** لحد أول tag ده هو الحد الأقصى. بعد ما tags تتعمل، الـ base هو آخر tag، فالاختبار بيغطي فرق أكبر، والـ `SchemaFloor` المرفوع بقاعدة «tag أقدم» بتتفحص في `release.yml` (M10.2).
- **المنفذ `18480` ثابت بالافتراض**، فتشغيلين مع بعض على نفس الجهاز محتاجين `DHOW_UPGRADE_PORT` مختلف.
- أسرار البيئة والمشروع مابتتفتحش بالـ API في الاختبار، وبتتغطّى بعدّ الصفوف و`keys status`. لو اتضاف مسار بيفتحها (مثلًا pipeline في الـ seed)، يتضاف للخطوة 2.

## اللي لسه
- التشغيل الليلي اللي في M10.1 مابقاش في `ci.yml` (مفيهوش `schedule` وإضافته هتشغّل الـ CI كله كل ليلة). لو احتجناه يتعمل workflow صغير بـ `schedule` و`workflow_dispatch` يشغّل `make upgrade-test` بس.
- سطر «اختبار الترقية أخضر على نفس الـ commit» في بوابة `release.yml` (M10.2) هيقرأ نتيجة الـ job ده.
