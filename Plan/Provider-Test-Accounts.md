# حسابات اختبار GitHub وGitLab (M4.5 وM4.6)

**اتكتبت:** 2026-12-03 · **لمين:** Sabry. دي الخطوات اللي بتفتح M4.5 وM4.6 وjob `providers` الليلي.

المصدر: أسماء المتغيرات في [`.github/workflows/providers.yml`](../.github/workflows/providers.yml)، وقبول M4.5 وM4.6 في [`M4-Pipelines.md`](M4-Pipelines.md)، و[ADR-0074](ADR/0074-git-connection-oauth-for-setup-deploy-keys-for-access.md).

**قواعد:**
- أي مفتاح أو توكن بيتحط في GitHub Secrets بس. ممنوع يتبعت في الشات أو يتكتب في ملف في الريبو.
- حسابات ومستودعات اختبار فاضية، مش حسابك الشخصي ولا مستودع فيه كود حقيقي.
- `DHOW_PROVIDERS_ENABLED` يفضل من غير قيمة لحد ما M4.5 يتدمج، لأن الـ job مكتوب إنه يفشل قبلها.

## اللي مطلوب في الآخر

| الاسم | النوع | المكان | بييجي من |
|---|---|---|---|
| `DHOW_GITHUB_APP_ID` | secret | environment `providers` | خطوة 2 |
| `DHOW_GITHUB_APP_PRIVATE_KEY` | secret | environment `providers` | خطوة 2 |
| `DHOW_GITHUB_FORK_TOKEN` | secret | environment `providers` | خطوة 3 |
| `DHOW_GITLAB_TOKEN` | secret | environment `providers` | خطوة 5 |
| `DHOW_GITHUB_TEST_REPOSITORY` | variable | الريبو `Khaymah/dhow` | خطوة 1 |
| `DHOW_GITLAB_TEST_PROJECT` | variable | الريبو `Khaymah/dhow` | خطوة 4 |

GitLab CE بيشتغل في حاوية جوه الـ CI، ومش محتاج حساب.

## GitHub

1. **مستودع الاختبار.** في مؤسسة `Khaymah` اعمل مستودع **public** فاضي باسم `dhow-provider-test` وفيه `README` بس. لازم public عشان حساب تاني يقدر يعمله fork ويفتح PR.
2. **GitHub App للاختبار.** من إعدادات مؤسسة `Khaymah` ← Developer settings ← GitHub Apps ← New GitHub App:
   - الاسم: `dhow-provider-test`، والـ Homepage: رابط الريبو.
   - Webhook: شيل علامة Active دلوقتي. عنوان الـ webhook بيتحدد في أول M4.5.
   - Repository permissions: `Contents: Read-only` و`Checks: Read and write` و`Pull requests: Read-only` و`Metadata: Read-only`.
   - Where can this app be installed: `Only on this account`.
   - بعد الإنشاء: انسخ الـ **App ID**، ودوس Generate a private key ونزّل ملف `.pem`.
   - Install App ← `Khaymah` ← Only select repositories ← `dhow-provider-test` بس.
3. **حساب تاني للـ fork.** اختبار سياسة الـ forks محتاج PR من حساب مش عضو في المؤسسة:
   - اعمل حساب GitHub تاني (أو استخدم حساب قديم مش عضو في `Khaymah`)، واعمل منه fork لـ `Khaymah/dhow-provider-test`.
   - من الحساب ده: Settings ← Developer settings ← Personal access tokens ← Tokens (classic)، بـ scope واحد `public_repo`، وبمدة 90 يوم.

## GitLab

4. **مشروع الاختبار.** على GitLab.com اعمل حساب اختبار (أو group جديد)، وفيه مشروع فاضي باسم `dhow-provider-test`. المسار الكامل (`<group>/dhow-provider-test`) هو قيمة `DHOW_GITLAB_TEST_PROJECT`.
5. **التوكن.** من الحساب ده: Preferences ← Access tokens، بـ scope `api`، وبمدة 90 يوم. التوكن ده بيمثّل توكن المستخدم وقت التجهيز (داو بيعمل بيه الـ deploy key والـ webhook وبيرميه، ADR-0074). لازم الحساب يبقى Maintainer أو Owner على المشروع.

## الحفظ في GitHub

6. في `Khaymah/dhow`: Settings ← Environments ← New environment باسم `providers`، وفيه الأربع secrets:
   - `DHOW_GITHUB_APP_ID`: رقم الـ App.
   - `DHOW_GITHUB_APP_PRIVATE_KEY`: محتوى ملف `.pem` كله بسطور البداية والنهاية.
   - `DHOW_GITHUB_FORK_TOKEN`: توكن خطوة 3.
   - `DHOW_GITLAB_TOKEN`: توكن خطوة 5.
7. في Settings ← Secrets and variables ← Actions ← Variables:
   - `DHOW_GITHUB_TEST_REPOSITORY` = `Khaymah/dhow-provider-test`
   - `DHOW_GITLAB_TEST_PROJECT` = مسار خطوة 4.
8. امسح ملف `.pem` من جهازك، وقول في الجلسة «الحسابات جاهزة» من غير أي قيمة.

## اللي ممكن يتغيّر

M4.5 وM4.6 لسه ما اتبنوش، فالتفاصيل دي مبنية على الخطة وأسماء المتغيرات الحالية:
- صلاحيات الـ App وأحداثه (`push` و`pull_request` و`check_run`) وعنوان الـ webhook بيتأكدوا في أول M4.5. تعديل الصلاحية بعدين خطوة واحدة من نفس الصفحة.
- تسجيل تطبيق GitLab OAuth (client id وsecret) بيتعمل وقت تجربة «اربط GitLab» على نسخة شغّالة، لأن الـ redirect URI بيعتمد على عنوان النسخة. مالوش متغير في الـ workflow دلوقتي.
- التوكنات بتخلص بعد 90 يوم، فتجديدها بيتسجّل في [`Status.md`](Status.md).
