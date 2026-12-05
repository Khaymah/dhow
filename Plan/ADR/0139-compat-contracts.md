# ADR-0139: عقود التوافق: الإعدادات والـ API و`.dhow.yml`، وشيل النسخة من `/meta`

- **الحالة:** مقبول.
- **التاريخ:** 2026-12-03
- **بينفّذ:** U12 في [`Plan/Upgrades-and-Help.md`](../Upgrades-and-Help.md) وM10.8، وقرار 8 في [ADR-0077](0077-upgrades-migrations-and-update-policy.md).
- **بيرتبط بـ:** [ADR-0112](0112-about-page-and-server-doctor.md) (كان بيحط `ServerBuild` في `/meta` العام).

## السياق
- مفيش أي مكان في الكود بيمنع شيل متغيّر بيئة أو endpoint أو نسخة `.dhow.yml` بدون إنذار.
- `/meta` العام (من غير دخول) كان بيرجّع `Version` و`Commit` ومعاهم `ServerBuild`، وده بيقول للمهاجم أنهي instances مش متحدّثة (R15-12 في `docs/security-model.md`).

## القرار
1. **الإعدادات:** `Config/Deprecations.go` فيه جدول القواعد (`DeprecatedEnv()`): الاسم القديم والجديد ونسخة البداية ونسخة الشيل. `Load` بيطبّقه قبل أي قراءة:
   - القديم بس: بيشتغل، وتحذير في الـ log مرة عند الإقلاع (`Config.Deprecations`).
   - الاتنين بقيم مختلفة: الإقلاع بيقف ويقول الاتنين (fail closed). الاتنين بنفس القيمة: تحذير بس.
   - بعد نسخة الشيل: القديم متحدد بيوقف الإقلاع ويقول الاسم الجديد. نسخة بناء مش semver (زي `dev`) مابتتحسبش «بعد الشيل» أبدًا.
   - الجدول فاضي النهارده لأن مفيش متغيّر اتغيّر اسمه. اختبار بيتأكد إن كل قاعدة مذكورة في جدول «متغيرات اتغيّرت» في `docs/install/configuration.md` بالنسختين.
2. **`"ConfigImports"`:** الجدول اتعمل بـ migration `00092` (expand). نسخ متغيّر بيئة اتشال للقاعدة هو الحالة الوحيدة اللي محتاجاه، ومفيش متغيّر النهارده بيتشال للقاعدة، فالكود اللي بيكتب فيه بييجي مع أول قاعدة من النوع ده. ماعملناش كود ميت يكتب في جدول مفيش حد بيقراه.
3. **الـ API:** `deprecated: true` ومعاه `x-dhow-deprecated-at` و`x-dhow-sunset` (`YYYY-MM-DD`) و`externalDocs.url` في `openapi.yaml`. الجدول في `App/Deprecations.go` (`DeprecatedOperations()`) واختبار `TestDeprecatedOperationsMatchTheOpenAPISpec` بيخليهم متطابقين، فمستحيل تعلّم عملية في الـ spec وماتتعلّمش في السيرفر، أو العكس.
   - الـ headers بتتحط في `Guard.Middleware` (مش middleware منفصل) لأنه الوحيد اللي بيعرف الـ route والـ rule والـ token في نفس المكان من غير مطابقة مسارات تانية. `Deprecation: @<unix>` (RFC 9745) و`Sunset: <HTTP-date>` (RFC 8594) و`Link: <url>; rel="deprecation"`، لكل من يستدعي العملية (جلسة أو token).
   - العدّ: لو المستدعي API token، بيتنشر حدث audit `api.deprecated_used` (الـ target هو `METHOD /path`، والـ `Via` و`ViaId` بيتحطوا تلقائي زي أي حدث بـ token). مرة واحدة في الساعة لكل (token، عملية) في ذاكرة السيرفر عشان سجل الـ audit مايغرقش، فالعدد في الـ audit هو عدد الساعات اللي اتستخدمت فيها، مش عدد الطلبات. الحد الأقصى 10,000 مفتاح في الذاكرة، وبعده بيتفضّى.
   - مفيش عملية متعلّم عليها `deprecated` النهارده، فالـ middleware متجرّب باختبارات على `Guard` (`Core/Auth/Deprecation_test.go`) مش على endpoint حقيقي.
4. **`.dhow.yml`:** النافذة N وN-1. `SupportedVersion` هو N و`OldestSupportedVersion` هو N-1 (لكن مش أقل من 1). نسخة N-1 بتعدّي مع warning `VERSION_DEPRECATED` في `dhow lint` وصفحة الـ run (رسالة بالنسختين في الـ CLI والواجهة). أي نسخة تانية `VERSION_UNSUPPORTED`. النهارده N = 1 فالتحذير مابيظهرش، والقاعدة `VersionVerdict(version, current, oldest)` متجرّبة بنافذة `{2, 1}`.
5. **`dhow migrate`:** هيكل بس. `--check` (الافتراضي) بيقول «لا حاجة إلى انتقال» والخروج `0` لملف حديث، `1` لملف محتاج انتقال أو بنسخة مش مدعومة أو مش صالح، `2` لخطأ قراية أو استخدام. `--write` ما بيكتبش حاجة لحد ما تبقى فيه نسخة أحدث (بيقول كده بخروج `2`). مفيش اتصال شبكة، واختبار الـ namespace بيتأكد بـ strace.
6. **`/meta` العام:** `Version` و`Commit` و`ServerBuild` اتشالوا **دلوقتي** مش بس اتعلّموا deprecated. السبب: خطة M10.8 بتقول في القبول «`/meta` من غير دخول مافيهوش النسخة»، فالقبول بيطلب الشيل مش التعليم. وقاعدة «بيمشي بالـ headers لمدة release» مابتتطبّقش على حقل في body: الـ headers بتتعلّق بالعملية كلها (وعلّمها `deprecated` كان هيطلّع تحذير لكل من يستدعي `/meta`، وده مش المقصود). وقبل GA مفيش clients بره (قرار 8 والقسم 7 في `Upgrades-and-Help.md`). النسخة بتفضل في `ServerBuild` جوه `GET /system/doctor` بعد الدخول.
   - **قراء `/meta` اللي اتعدّلوا:** `useServerBuildChanged` (شريط «أعد تحميل الصفحة») بقى بيسأل `/system/doctor` كل 5 دقائق بدل `/meta`، وصف النسخة اتشال من `BuildInfoCard` ومن `ServerStatusCard` (النسخة بتظهر في صفحة «عن داو»). `deploy/smoke.sh` ومعاه docs بتقرا `SetupRequired` بس. اختبار `TestMetaBodyHasNeitherTheVersionNorTheCommit`.

## البدائل اللي اترفضت
- **`ServerBuild` في `/me`** (زي ما قرار 20 كان مكتوب): الواجهة موديول `System` ممنوع يستورد `Session`، و`/system/doctor` موجود وفيه `ServerBuild` لكل مستخدم مسجّل، فمفيش حاجة تتضاف في الـ API.
- **middleware منفصل بيطابق المسار:** كان هيعيد مطابقة المسارات اللي `Guard` عارفها، ومايعرفش الـ token.
- **audit حدث لكل طلب:** عملية مستخدمة بالثانية كانت هتملا سلسلة الـ audit.
- **شيل `Version` و`Commit` بعد release بعلامة deprecated:** يعارض قبول الخطة، ومفيش clients قبل GA.

## اللي اتقبل
- شريط إعادة التحميل بيعمل طلب `/system/doctor` (فيه فحص الجاهزية) كل 5 دقائق لكل تبويب مفتوح بدل استعلام `/meta` الرخيص. مقبول لأنه بيحصل بعد الدخول بس وبفاصل طويل.
- صفحة الحالة والـ Home مابقوش بيعرضوا النسخة، وهي في «عن داو».
- عدّ الاستخدام في الـ audit بالساعة مش بالطلب.
