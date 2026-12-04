# خطة إنهاء داو لحد أول نسخة production

**بدأت:** 2026-12-03 · **الطلب:** Sabry: «كمل الشغل الناقص كله بالتوازي، عايزين نخلص المشروع».

الملف ده قايمة متابعة بين الجلسات. التفاصيل في خطة كل مرحلة، والحالة في [`Status.md`](Status.md).

**القيود:**
- الـ push على branch واحد بس (`feat/charming-planck-gq8quz`)، فالتوازي بيحصل في الشغل نفسه، والدمج PR ورا PR.
- الـ CI على `main` بس ([ADR-0119](ADR/0119-ci-runs-on-main-only.md)): الفحص قبل الدمج `make check` محلي، وتشغيل يدوي للتغيير الخطير.
- كل مرحلة بتبدأ بخطة في `Plan/` وأسئلة بيجاوبها Sabry قبل التنفيذ.

## الموجة 1: خطط وتنضيف (2026-12-03)

- [x] دمج #171 وتحديث `Status.md`
- [x] `M9-Hardening.md` (خطة + أسئلة)
- [x] `M10-Public-Beta.md` (خطة + أسئلة)
- [x] `M11-GA.md` (خطة + أسئلة)
- [x] `FuzzCloneUrl` الليلي: السبب والإصلاح
- [x] بوابة الدور لشرائح `secret-edit-*` و`variable-edit-*` و`registry-edit-*`
- [x] إجابات Sabry على أسئلة الخطط التلاتة (القسم «إجابات Sabry» في كل خطة، و[ADR-0120](ADR/0120-internal-security-review-only.md))
- [ ] PR للموجة 1 ودمجه

## الموجة 2: تنفيذ M9 (بعد إجابات Sabry على أسئلة الخطة)

- [x] M9.1: `internal/backup` و`dhow-server backup create|list|verify|restore` (U5)، [ADR-0121](ADR/0121-backup-format-and-restore-rules.md). تلات مراجعات أمنية مستقلة، وكل Medium اتقفل. فاضل 3 Low في M9.8 (في [`M9-Findings.md`](M9-Findings.md))
- [x] M9.4: اختبارات الحمل و`make load` ([ADR-0122](ADR/0122-load-tests.md))، والـ job الليلي `load-nightly.yml`. فاضل أول تشغيل `full` أخضر على `main`، وتثبيت الحدود بعد أسبوعين
- [x] M9.5: جرد الـ fuzz ([ADR-0123](ADR/0123-fuzz-inventory-and-campaign.md)، و[`M9-Fuzz-Inventory.md`](M9-Fuzz-Inventory.md)): 35 target جديد، وإصلاحين، وثغرة Medium في فحص Compose اتقفلت. فاضل: حملة الـ 60 دقيقة (تتشغّل يدوي بعد الدمج على `main`)، وأربع مناطق محتاجة جرد أعمق قبل M9.7
- [x] M9.6: مراجعة التهديدات (`docs/security-model.md` §16) ونطاق المراجعة (`docs/security/pentest-scope.md`) ونتيجة مراجعة M7 (§16.4). فاضل: قرار Sabry على صفوف «ينتظر Sabry» في §16.3، وصفوف النسخ الاحتياطي بعد دمج M9.1، وجرد الـ fuzz من M9.5
- [x] M10.1: اختبار الترقية في الـ CI (U3)، [ADR-0125](ADR/0125-upgrade-test-in-ci.md). فاضل أول تشغيل أخضر على `main`
- [x] M11.2: نافذة بروتوكول الـ runner N وN-1، [ADR-0126](ADR/0126-runner-protocol-window.md). `TargetVersion` وعرض الواجهة اتنقلوا لـ M11.5
- [x] M11.6أ: قناة الإعلانات الأمنية والقوالب ([ADR-0127](ADR/0127-security-advisory-channel.md)). فاضل منها `docs/security/verify-release.md` لأنه محتاج release حقيقي يتجرّب عليه
- [x] M9.7: ست مراجعات داخلية مستقلة بسياق نضيف ([ADR-0120](ADR/0120-internal-security-review-only.md)). مفيش Critical ولا High، و7 Medium و13 Low و8 Info في [`M9-Findings.md`](M9-Findings.md)
- [x] M9.2: مفتاح النسخ في المثبّت، و`DHOW_BACKUP_MAX_BYTES` و`DHOW_BACKUP_KEEP`، والـ timer اليومي، و`migrate dry-run --against-backup`، و`docs/install/backup.md` ([ADR-0128](ADR/0128-backup-operations.md)). مراجعة أمنية مستقلة: واحد Medium و6 Low و5 Info، وكلهم اتقفلوا (M92 في [`M9-Findings.md`](M9-Findings.md))
- [ ] M9.8: دخل منها الـ runner driver ([ADR-0130](ADR/0130-runner-image-store-limits.md))، والـ throttle ([ADR-0132](ADR/0132-runner-auth-throttle-per-runner.md))، وM91-10، والـ masking (M97E-1 وE-2 بعد تلات مراجعات)، والـ fencing بعد الاسترجاع ([ADR-0133](ADR/0133-fencing-after-restore.md))، وإصلاحات السيرفر الصغيرة (M97A-3 وA-5 وM98B)، وCompose (M97F و M98F، [ADR-0131](ADR/0131-compose-project-name-is-unique-per-host.md)). والـ step-up ([ADR-0129](ADR/0129-step-up-for-registration-tokens-and-admin-grants.md)، M97A-1 وA-2 وM98A، بعد مراجعتين). لسه: `make check` كامل على الكل
- [ ] M9.3: سيناريوهات الفوضى التلاتة الجديدة خضرا في workflow `chaos` (وطلّعت M93-1 واتقفلت بـ [ADR-0134](ADR/0134-migration-run-lock.md))، وتمرين الاسترجاع `m9` أخضر في `demo` على `932a86e` (55 فحص). وبعده M9.9
- [ ] M4.5 ([ADR-0135](ADR/0135-github-app-integration.md)): على الـ branch بعد مراجعتين مستقلتين وإصلاح الـ 3 Low من الجولة التانية. فاضل أول تشغيل على GitHub حقيقي (workflow `providers`)
- [ ] M4.6 ([ADR-0136](ADR/0136-gitlab-connection-oauth-for-setup.md)): على الـ branch بعد مراجعتين (الـ 2 Medium اتقفلوا، و5 Low من الجولة التانية اتصلّحوا). فاضل أول تشغيل على GitLab حقيقي (workflow `providers`)
- [ ] M10.6: مولّد موقع الوثائق و`pages.yml` على الـ branch ([ADR-0137](ADR/0137-docs-site-generator.md)). فاضل تفعيل GitHub Pages من Sabry وأول نشر
- [x] M10.8: عقود التوافق على الـ branch ([ADR-0139](ADR/0139-compat-contracts.md)، migration `00092`)
- [x] M9.9: وثائق إقفال M9 على الـ branch (§16.5 في نموذج الأمان بالنسختين). فاضل لإقفال M9: التلات ليالي الخضرا على `main`
- [ ] M10.2: هندسة الـ releases وحزمة Compose على الـ branch ([ADR-0140](ADR/0140-release-engineering-and-compose-bundle.md))، وإصلاحات مراجعتها الأمنية (High واحد وMedium واحد) دخلت. فاضل tag تجريبي على fork (Sabry أو من GitHub)
- [ ] M10.3 ([ADR-0141](ADR/0141-signed-update-feed.md)): على الـ branch بـ root اختبار، وإصلاحات جولتين مراجعة دخلت (4 High و7 Medium). فاضل الـ ceremony بتاع المفاتيح وبيئة `release-feed` (Sabry)
- [x] ملفات المجتمع من M10.10: نماذج الـ issues وCode of Conduct وصفحة المجتمع على الـ branch
- [x] M10.4 ([ADR-0142](ADR/0142-update-check-policy-and-proxy.md)) وM10.5أ ([ADR-0143](ADR/0143-updater-engine.md)): على الـ branch بعد مراجعة مستقلة لكل واحد وإصلاح كل اللي طلع
- [x] M10.5ب ([ADR-0143](ADR/0143-updater-engine.md)): الـ units وزرار التحديث وبوابة `NEEDS_ATTENTION` على الـ branch، بعد مراجعتين مستقلتين (F1 لـ F8 ثم N1 لـ N8) واتصلّح كل اللي طلع. فاضل أول تشغيل أخضر لـ `updater-e2e` على VM
- [x] M10.9 ([ADR-0144](ADR/0144-install-hardening-for-beta.md)): فحوص doctor المؤجلة (عمر النسخة الاحتياطية، ومصدر كل إعداد، وفحوص الـ host من `host.json`) وتنصيب السيرفر على Debian 13 وUbuntu 26.04 تحت QEMU، بعد مراجعة أمنية (Medium واحد وLow واحد واتصلّحوا). فاضل أول تشغيل أخضر للـ VM وتجارب الـ VPS الحقيقية (Sabry)
- [ ] M10.10: §16.7 في نموذج الأمان وملاحظات 0.1.0 على الـ branch. فاضل `docs/roadmap.md` وأول tag (Sabry من GitHub) بعد حفل المفاتيح وقفل M9

## الموجة 3: M10 ثم M11

- [ ] M10: M10.6 وM10.8 وM10.2 دخلوا (M10.7 اتشالت من النطاق، [ADR-0138](ADR/0138-deploy-center-importer-out-of-scope.md))، وM10.3 وM10.4 وM10.5أ وM10.5ب وM10.9 دخلوا، ووثائق M10.10 دخلت. فاضل تشغيل الـ VM أخضر وأول tag
- [ ] M11: M11.3 وM11.4 وM11.5 بالتوازي بعد M10، ثم M11.6ب ثم M11.7 ثم M11.8 و`v1.0.0`

## واقف على Sabry أو طرف خارجي

- [x] حسابات اختبار GitHub وGitLab (M4.5 وM4.6): Sabry جهّزها يوم 2026-12-03 (4 secrets في environment `providers` و2 variables). `DHOW_GITLAB_TEST_PROJECT` اتصحّح لمسار المشروع الفعلي وملف الـ `.pem` اتمسح (تأكيد Sabry). التوكنات بتخلص حوالي 2027-03-03
- [x] ~~اختبار اختراق خارجي ومراجعة خارجية لمسارات الدخول (M9)~~: اتلغى بقرار Sabry (ADR-0120)
- [ ] توقيع `A11y-Manual-Checklist.md` ومراجعة `M7-Arabic-Copy-Review.md`
- [ ] تشغيل `deploy/m6-demo/run.sh` على VPS نضيف بـ Debian 13: اتأجّل لبعد أول فرق (قرار 8 في M10)
- [ ] تفعيل GitHub Pages وGitHub Discussions من إعدادات الريبو (M10.6 وM10.10)
- [ ] مستودع `Khaymah/dhow-action` والسر `DHOW_ACTION_DEPLOY_KEY`
- [ ] تشغيل «No AI attribution» يدوي مرة من Actions
- [ ] طلبات Dependabot المفتوحة: دمج الجاهز وقفل #168
