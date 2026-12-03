# خطة إنهاء داو لحد أول نسخة production

**بدأت:** 2026-12-03 · **الطلب:** Sabry: «كمل الشغل الناقص كله بالتوازي، عايزين نخلص المشروع».

الملف ده قايمة متابعة بين الجلسات. التفاصيل في خطة كل مرحلة، والحالة في [`Status.md`](Status.md).

**القيود:**
- الـ push على branch واحد بس (`feat/charming-planck-gq8quz`)، فالتوازي بيحصل في الشغل نفسه، والدمج PR ورا PR.
- الـ CI على `main` بس ([ADR-0119](ADR/0119-ci-runs-on-main-only.md)): الفحص قبل الدمج `make check` محلي، وتشغيل يدوي للتغيير الخطير.
- كل مرحلة بتبدأ بخطة في `Plan/` وأسئلة بيجاوبها Sabry قبل التنفيذ.

## الموجة 1: خطط وتنضيف (2026-12-03)

- [x] دمج #171 وتحديث `Status.md`
- [ ] `M9-Hardening.md` (خطة + أسئلة)
- [ ] `M10-Public-Beta.md` (خطة + أسئلة)
- [ ] `M11-GA.md` (خطة + أسئلة)
- [ ] `FuzzCloneUrl` الليلي: السبب والإصلاح
- [ ] بوابة الدور لشرائح `secret-edit-*` و`variable-edit-*` و`registry-edit-*`
- [ ] PR للموجة 1 ودمجه

## الموجة 2: تنفيذ M9 (بعد إجابات Sabry على أسئلة الخطة)

- [ ] المراحل الفرعية اللي تتبني بالتوازي (تتملى من `M9-Hardening.md`)

## الموجة 3: M10 ثم M11

- [ ] تتملى من `M10-Public-Beta.md` و`M11-GA.md`

## واقف على Sabry أو طرف خارجي

- [ ] حسابات اختبار GitHub وGitLab (M4.5 وM4.6)
- [ ] اختبار اختراق خارجي ومراجعة خارجية لمسارات الدخول (M9)
- [ ] توقيع `A11y-Manual-Checklist.md` ومراجعة `M7-Arabic-Copy-Review.md`
- [ ] تشغيل `deploy/m6-demo/run.sh` على VPS نضيف بـ Debian 13
- [ ] مستودع `Khaymah/dhow-action` والسر `DHOW_ACTION_DEPLOY_KEY`
- [ ] تشغيل «No AI attribution» يدوي مرة من Actions
- [ ] طلبات Dependabot المفتوحة: دمج الجاهز وقفل #168
