# ADR-0129: رمز تسجيل الـ runner ومنح دور admin بيطلبوا العامل الحالي وجلسة متصفح بس

- **الحالة:** مقبول.
- **التاريخ:** 2026-12-03
- **بيكمّل:** [ADR-0039](0039-oidc-api-tokens-preferences.md) (الـ API tokens ومسارات `AllowTokens`) و[ADR-0041](0041-runner-identity-and-registration.md) (تسجيل الـ runner) و[ADR-0100](0100-second-factor-for-writing-a-target-key-secret.md) (العامل الحالي لكتابة سر حساس).

## السياق
المراجعة الداخلية M9.7 لقت ثغرتين Medium بنفس الشكل، `M97A-1` و`M97A-2` في `Plan/M9-Findings.md`:
- **`M97A-1`:** `POST /organizations/{id}/runner-registration-tokens` مافيهوش `ConfirmFactor` وعليه `AllowTokens`. جلسة مسروقة أو PAT بـ `runner.manage` يعمل registration token، ويسجّل runner مزيّف ياخد أسرار الـ jobs اللي بتطابق الـ labels بتاعته.
- **`M97A-2`:** منح دور `admin` (بدعوة أو تغيير دور أو binding على فريق أو إنشاء فريق بدور) مابيطلبش العامل الحالي ومسموح بـ PAT. العامل كان مطلوب للـ `owner` بس. الحساب اللي اتعمل بالطريقة دي بيفضل بعد ما الـ PAT يتلغي.

في الحالتين اللي بيسرق جلسة أو PAT بيطلع منها بقدرة بتعيش أطول من السرقة نفسها، وباقي العمليات الحساسة (تغيير مفتاح target، قناة إشعارات، PAT جديد، نقل الملكية) كانت بالفعل بتطلب العامل الحالي وجلسة متصفح.

## القرار
1. **إنشاء registration token** بيطلب `CurrentFactor` في الـ body (نفس الشكل `{Method, Password|Code|ChallengeId+Credential}` ونفس الأخطاء: `INVALID_CURRENT_FACTOR` مع Retry-After من نفس الـ throttle بتاع الـ step-up)، ومن جلسة متصفح بس. المسار اتشال منه `AllowTokens` و`ApiToken` اتشال من `security` في `openapi.yaml`، فالـ PAT بيرجع `403 SESSION_REQUIRED`.
2. **منح دور admin أو أعلى** بيطلب نفس الحاجتين. "admin أو أعلى" بيتحدد من `policy.AtLeast(role, policy.RoleAdmin)` (ترتيب الأدوار في `Core/Policy/Rank.go`) مش من قايمة نصوص. الحالات:
   - دعوة بالدور ده،
   - تغيير دور عضو للدور ده (وبيتضاف لشرط الـ owner الموجود: منح owner أو سحبه),
   - ربط الدور ده بفريق (إنشاء binding أو تغييره)،
   - إنشاء فريق بـ `Role` ده (بيعمل binding في نفس الطلب)،
   - **إعادة إرسال دعوة** (`/resend`) دورها المخزّن admin أو أعلى: الدور بيتقرا من الصف المقفول مش من الطلب، والعامل بيتفحص قبل `ReissueInvitation`، لأن الرابط الجديد لدعوة admin هو نفسه منح admin،
   - **إضافة أي عضو لفريق** عنده binding بدور admin أو أعلى (`POST /teams/{teamId}/members`): القاعدة بسيطة ومقصودة، أي إضافة لفريق من النوع ده بتطلب جلسة متصفح والعامل الحالي. القراءة بتحصل جوه نفس الـ transaction اللي بتقفل الفريق، ومش بنقارن بالدور الفعلي للعضو المضاف عشان ما نعملش قراءة تانية ممكن تتسابق معاها.
3. **الأدوار الأقل** (maintainer وتحت) ماتغيّرتش: بتشتغل بـ PAT ومن غير عامل حالي.
4. **ترتيب الفحص:** الجلسة (`SESSION_REQUIRED`) الأول، وبعدين غياب العامل (`VALIDATION_FAILED` على `CurrentFactor` في المسارات الأربعة بتاعة الأعضاء، وهي نفس الرد الموجود لمنح owner، و`INVALID_CURRENT_FACTOR` في registration token زي كل مسارات الـ step-up الجديدة)، وبعدين فحص العامل نفسه، وده اللي بيتعدّ في الـ throttle. فحص `CanGrant` بيجي قبل العامل في الـ bindings عشان طلب مرفوض لدور ما ياكلش محاولات.
5. **الواجهة** بتسأل عن العامل في نفس المكوّن اللي بيستخدمه باقي الـ step-up (`useFactorAction` و`FactorFields`): نموذج رمز التسجيل دايمًا، ونموذج الدعوة ونموذج تغيير الدور ونموذج دور الفريق ونموذج فريق جديد لما الدور المختار admin أو أعلى بس.
6. **الأدوات اللي كانت بتنادي الـ endpoint** (`deploy/smoke.sh` و`deploy/systemd/smoke-*.sh` و`deploy/dev/lib/stack-api.sh` و`deploy/upgrade-test/run.sh` و`deploy/bench` واختبار chaos بتاع الـ runner) اتعدّلت وبقت بتبعت العامل. ملفات `curl` في `docs/runner/register.md` اتشالت وحلّ محلها شرح مسار الواجهة وجملة صريحة إن الـ API token مايقدرش.

## تغيير سلوك للأتمتة
- **أي سكربت أو CI كان بيعمل registration token بـ PAT هيبدأ يستلم `403 SESSION_REQUIRED`.** مفيش بديل بـ PAT. التسجيل بقى خطوة بشرية من الواجهة، والـ runner نفسه بيسجّل بالرمز اللي طلع (`dhow-runner register --token-file -`).
- **أي سكربت بيدعو أو بيرقّي لـ admin أو بيربط admin بفريق بـ PAT** هيستلم `403 SESSION_REQUIRED`. الدعوات والتغييرات للأدوار الأقل لسه شغالة بالـ PAT زي ما كانت.
- لا migration ولا تغيير في شكل البيانات. تغيير الـ API هو حقل `CurrentFactor` الاختياري في أربع requests (والإلزامي في registration token) وشيل `ApiToken` من مسار واحد.

## البدائل اللي اترفضت
- **نسيب الـ PAT مسموح وراء permission مخصوصة** (مثلًا `runner.register` و`member.grant-admin` لا تدخل في أي scope افتراضي): بتحافظ على الأتمتة، بس بتسيب نفس الثغرة مفتوحة لأي PAT اتمنحت له الـ permission، ومعنى "PAT مسروق ما يطلعش منه حساب بيعيش أطول منه" بيضيع. وبتزوّد scopes جديدة لازم تتشرح وتتراجع. الأتمتة الفعلية لتسجيل runners كتير مش حاجة في الـ self-hosted اللي داو مستهدفاه دلوقتي، ولو ظهرت الحاجة ليها ADR جديد بتصميم مخصوص (مثلًا رمز مش بيتمنح لـ PAT بس بيتطلب موافقة).
- **العامل الحالي من غير تقييد على الجلسة:** الـ PAT مايقدرش يأكّد عامل أصلًا (`ConfirmFactor` بيرفضه)، فالنتيجة كانت هتبقى نفس الرد بس برسالة أقل وضوحًا. فضّلنا إن المسار يقول `SESSION_REQUIRED` صراحة.
- **نفس القاعدة على أي دور فوق developer:** بيوسّع أثر التغيير على أتمتة شغالة من غير ما يقفل مسار هجوم فعلي، لأن maintainer وتحت مابيشوفوش أسرار المؤسسة ولا بيديروا أعضاء.

## التبعات
- **خطوة زيادة للمستخدم** في إنشاء رمز التسجيل ودعوة admin: كتابة العامل. ده مقصود، ومتّسق مع باقي العمليات الحساسة.
- **الـ throttle مشترك** مع باقي عمليات الـ step-up: محاولات غلط هنا بتقفل التأكيد في أماكن تانية لنفس المستخدم، وده نفس السلوك الموجود.
- **اتقبل ومش هيتصلح (M98A-3):** دعوات admin اللي اتعملت قبل الترقية بتفضل صالحة لحد ما تنتهي (7 أيام). قبولها مش بيعدّي على العامل لأنه بيتم من صاحب الرابط مش من المنفّذ. لو في شك في دعوة قديمة، تتلغي وتتعمل من جديد.
- ربط admin بفريق فيه أعضاء بالفعل متغطي بمسارات الـ binding نفسها (طلب بدون عامل بيتقفل)، وفيه اختبار ليه.
- اختبارات الـ regression: `TestARegistrationTokenNeedsTheCurrentFactor` و`TestAWrongFactorIsRefusedAndCountedByTheThrottle` و`TestAnAPITokenCannotCreateARegistrationToken` و`TestACorrectFactorCreatesARegistrationToken` في `Modules/Runners/Test/E2E/TokenFactor_test.go`، و`TestGrantingAdminWithoutTheCurrentFactorIsRefused` و`TestGrantingAdminWithAWrongFactorIsRefusedAndThrottled` و`TestAnAPITokenCannotGrantAdmin` و`TestGrantingAdminWithTheCurrentFactorSucceeds` و`TestLowerRolesStillWorkWithAnAPITokenAndNoFactor` في `Modules/Identity/Test/E2E/AdminGrant_test.go`، واختبارات إعادة الإرسال وإضافة العضو للفريق وقراءة الدور بحزم وTOTP وكود الاسترداد في `AdminGrantFollowUp_test.go`. وجدول الـ routes (`RouteTable_test.go`) بيغطي صف لكل دور وصف بـ API token للمسار اللي اتشال منه `AllowTokens`.

## اللي لسه
- **قرار:** لو ظهرت حاجة لأتمتة تسجيل runners، تصميم مخصوص بدل الرجوع لـ PAT.
