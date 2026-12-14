# ADR-0151: ثلاث مخاطر من M9 اتصلّحت: كتابة الـ cache، وربط هوية Git للمراجع، وحقل Actor في أحداث الإصدار

- **الحالة:** مقبول.
- **التاريخ:** 2026-12-14
- **بينفّذ:** ADR-0149 (قرارات المخاطر المقبولة في M9) للصفوف R12-7 وR13-2 وR14-5 من `docs/security-model.md` §16.3.
- **بيكمّل:** [ADR-0078](0078-artifacts-cache-and-blob-store.md) (الـ cache) و[ADR-0084](0084-secret-delivery-forks-and-cache.md) (الـ forks والـ cache) و[ADR-0086](0086-deployment-approvals.md) (الموافقات).

## السياق
- R12-7: أي حد يعمل push على أي branch كان بيملا cache الـ branch ده، وبيقرا الـ branch التاني من الـ cache بتاع `main` لو مفيش عنده. الـ cache بتاع `main` ماكانش بيتكتب فيه إلا من `main`، بس branch تاني كان بيكتب في نطاقه ويتقري بعدين من نفس الـ branch.
- R13-2: في Git العام اسم اللي عمل الـ push نص جاي من الـ webhook ومش متحقق منه. منع الموافقة الذاتية (`SELF_REVIEW_NOT_ALLOWED`) بيشتغل بس لو المراجع ربط حسابه على سيرفر Git بحسابه في داو. اللي مش مربوط كان بيوافق على push بتاعه من غير ما حد يعرف.
- R14-5: أحداث الإصدار في سجل التدقيق (`deployment.release_*`) كان فيها `Actor` من `"PipelineRuns"."Actor"`، وده اسم المزوّد أو مؤلف Git ومش متحقق منه، جنب `ActorUserId` الموثوق.

## القرار
1. **الـ cache بيتكتب من الـ branch الافتراضي بس.**
   - الكتابة (رفع الـ blob و`CommitCache`) مسموحة بس لـ run مش fork، وعلى آخر commit في الـ ref، ونطاقه هو نطاق الـ branch الافتراضي للمستودع. أي run تاني (branch تاني، أو tag، أو PR من نفس المستودع، أو run يدوي على commit قديم) بيرجع له `CACHE_READ_ONLY`، والـ runner بيحوّلها لتحذير في السجل من غير ما يفشّل الـ job (السلوك ده كان شغّال أصلًا للـ forks).
   - القراءة: كل run مش fork بيقرا نطاق الـ branch الافتراضي بس. والـ forks زي ما كانت (`ForkCacheRestore`).
   - **قرار محتاج تنبيه:** الـ run على branch تاني ماعادش بيقرا نطاقه هو، حتى لو فيه entries اتكتبت قبل القاعدة دي. السبب إن القاعدة كلها إن اللي بيرفع لـ branch مايحطش حاجة تتقري بعد كده، والـ entries القديمة مالهاش صاحب نثق فيه. فالـ entries دي بتفضل في الجدول ومابتتقريش، وبتتمسح الأول لما المشروع يعدّي `DHOW_CACHE_MAX_BYTES_PER_PROJECT` (الترتيب الحالي بيأخّر نطاق الـ branch الافتراضي). مفيش migration.
   - الثمن: الـ feature branches بتبني من cache الـ `main` بس، وبتحتاج `main` يكون كتب cache الأول.
   - لو الـ run كتب الـ cache مفروض يكون على الـ branch الافتراضي بالاسم، فمشروع من غير repository (ingest) مالوش cache يتكتب.
2. **المراجع على Git العام لازم يكون مربوط.**
   - لو المستودع `generic`، والبيئة `AllowSelfApproval` مقفول، والـ run ليه `Actor` نص (push من webhook)، والمراجع مالوش أي identity فيها `Login` و`Issuer` على نفس host المستودع: الموافقة والرفض بيرجعوا `403 GIT_IDENTITY_NOT_LINKED` (مترجم في السيرفر عربي وإنجليزي، ومعاه سطر الحل في `I18n.Fix` ورابط الوثائق). الرسالة نفسها بتقول للمستخدم يدخل داو بحسابه على سيرفر Git ده من صفحة حسابه.
   - الفحص بعد `REVIEWER_NOT_ELIGIBLE` وبعد `SELF_REVIEW_NOT_ALLOWED`، فصاحب الـ run مابيتعاملش على إنه «مش مربوط».
   - الـ run اللي ليه `TriggeredByUserId` وبدون `Actor`، وGitHub وGitLab (الاسم متحقق منه)، وrun من غير مستودع: مفيهمش قاعدة جديدة. التخطّي (`bypass`) مالوش علاقة.
   - قايمة «موافقاتي» (`Mine`) ماتغيّرتش: المراجع اللي مش مربوط بيشوف الطلب ويقدر يجرّب، والخطأ هو اللي بيشرح له. ده عشان مايبقاش الطلب مخفي من غير تفسير.
   - **نتيجة لازم تتعرف:** لو مفيش سيرفر OIDC على نفس host المستودع (يعني مفيش identity ممكن تتطابق)، ماحدش يقدر يوافق على push من Git عام غير اللي المدير فتح له `AllowSelfApproval`. ده الأمان المقصود، والخيار موجود للمدير.
3. **`Actor` اتشال من أحداث الإصدار.** `deployment.release_*` بقت بتحمل `ActorUserId` بس (اللي شغّل الـ run)، والواجهة بتعرض اسمه من حساب المستخدم عن طريق `useActors` (`ActorUserId` ← الاسم من السيرفر). الأحداث القديمة بتحتفظ بالحقل اللي اتكتب فيها لأن السلسلة (hash chain) مابتتعدّلش، والمفتاح `Actor` اتشال من القايمة المسموحة للـ audit فمفيش حدث جديد يكتبه.
   - **التوافق:** مفيش حقل `Actor` في بروتوكول الـ runner (`DeployEvent`) ولا في الـ plugins ولا في الـ openapi، فمفيش plugin بيبعته. الحقل كان بيتاخد من الـ run على السيرفر. وحقل `Actor` بتاع `Run` في الـ API (اسم الـ push في قايمة الـ runs) ماتغيّرش، ولا `Provenance.Actor` في الـ ingest. لو plugin أو runner بعت أي حقل زيادة، السيرفر بيتجاهله ومابيفشلش.

## البدائل اللي اترفضت
- **الكتابة لكل branch بنطاقه وقراءة نطاقه:** ده الوضع القديم، وهو سبب الخطر.
- **قراءة نطاق الـ branch نفسه للـ entries القديمة:** بيسيب entries ماحدش يقدر يقول مين كتبها تتقري، وكمان بيعقّد الكود بنطاقين للقراءة.
- **منع المراجع غير المربوط من رؤية الطلب:** بيخفي الطلب من غير سبب. الأوضح خطأ بيشرح.
- **حذف `Actor` من الـ audit القديم:** بيكسر الـ hash chain.
- **حظر الموافقة على Git العام بالكامل:** بيقفل الميزة على اللي مفيش عنده OIDC، والبديل `AllowSelfApproval` موجود أصلًا.

## العواقب
- أول run على `main` بعد الترقية بيملا الـ cache من جديد، وباقي الـ branches بتستفيد منه.
- الـ cache بتاع الـ PRs والـ tags والـ feature branches ماعادش بيتبني، فأول builds عليها ممكن تبقى أبطأ.
- الاختبارات: `TestABranchOtherThanTheDefaultReadsTheDefaultBranchAndNeverWrites` وغيرها في `apps/server/internal/Modules/Artifacts/Test/E2E/Cache_test.go`، و`TestAReviewerWithoutAGitAccountOnTheRepositoryHostCannotDecideAGenericPush` في `apps/server/internal/Modules/Pipelines/Test/E2E/Approvals_test.go`، و`TestTheReleaseAuditEventsCarryTheDigestTheRunnerAndWhoStartedTheRun` في `ReleaseAudit_test.go`.
