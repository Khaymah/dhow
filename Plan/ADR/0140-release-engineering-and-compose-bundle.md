# ADR-0140: هندسة الـ releases وحزمة Compose (M10.2، U7 الجزء الأول)

- **الحالة:** مقبول.
- **التاريخ:** 2026-12-04
- **بيكمّل:** [ADR-0077](0077-upgrades-migrations-and-update-policy.md) (قواعد expand/contract والـ `-- dhow:floor`، وقاعدة «الـ patch فيه `expand` بس»)، و[ADR-0125](0125-upgrade-test-in-ci.md) (بوابة «اختبار الترقية أخضر على نفس الـ commit»)، و[ADR-0119](0119-ci-runs-on-main-only.md) (الـ CI على `main` بس).

## السياق
`release.yml` كان بيبني الصور والأرشيفات ويوقّعها، لكن:
- الـ body بتاع الـ GitHub Release بييجي من `--generate-notes` (عناوين الـ PRs زي ما هي، من غير تجميع).
- مفيش حاجة بتمنع patch فيه migration `contract`، ولا `-- dhow:floor` بيشاور على نسخة ماحصلتش، ولا release من غير ملاحظات بالنسختين.
- الـ Compose كان بالـ `git clone` على الـ repo، والصورة `:latest` اللي بتتحرك.
- ملف `0.1.0.md` فيه عنوان واحد بس، والمولّد `pnpm gen:help` بيقبل أربع عناوين ثابتة.

## القرار
1. **`deploy/release/changelog`** (Go، من غير اعتماديات): بيقرا `git log --no-merges` بين الـ tag السابق والحالي، وبيجمّع `feat` و`fix` و`perf` و`security` و`deprecate` بـ Conventional Commits ورقم الـ PR (`(#123)` في آخر العنوان)، وبيطبع الـ body. أي نوع تاني (`chore` و`docs`...) مابيظهرش.
   - **عناوين الـ commits نص مش موثوق:** الأمر `git` بيتبني argv من غير shell، والـ tags بتتفحص بـ regex صارم قبل أي استخدام (`v1.2.3` أو `v1.2.3-rc.1`)، وبيتحط `--end-of-options` قبل الـ range و`--` بعده. والوصف بيتنضّف: أحرف التحكم والأسطر الجديدة بتتشال، والـ Markdown (`` ` `` و`*` و`_` و`[` و`]` و`<` و`>` و`|` و`~` و`&` و`!` و`\`) بيتعمله escape، وبعد `@` بيتحط zero-width space عشان ماحدش يتعمله mention، والطول 200 حرف.
   - بيتولّد في `release-gates.yml` ويترفع كـ artifact (`release-notes`)، و`publish-binaries` بيستخدمه بـ `--notes-file` بدل `--generate-notes`. الـ job اللي عنده `contents: write` ماشغّلش كود من الـ repo.
2. **نوع الإصدار:** الـ tag السابق هو أعلى tag **مستقر** (من غير `-rc`) رقمه أقل من الإصدار (بالـ major.minor.patch من غير الـ prerelease). النوع `major` لو الـ major اتغيّر، و`minor` لو الـ minor، وإلا `patch`، و`initial` لو مفيش tag سابق. يعني `v0.1.0` بعد `v0.0.x` هو minor (semver حرفي، من غير معاملة خاصة للـ `0.x`). والـ `-rc.N` بيتقارن بنفس الـ tag المستقر السابق، فالـ rc بتاع `0.2.0` هو minor.
3. **بوابات الإصدار** (`deploy/release/gate`، بتقرا من الـ tag نفسه بـ `git show` مش من الشجرة الشغالة):
   - **patch:** كل migration اتضاف بين الـ tag السابق والحالي لازم يبقى فيه `-- dhow:phase expand` مرة واحدة بالظبط. مفيش phase أو اتنين أو `contract` بيفشّل. القواعد التفصيلية للـ expand (M1 لـ M11) بتفضل في `Compat_test.go` والـ hook، والبوابة ما بتكرّرهاش، هي بس بتقرا سطر الـ phase.
   - **الـ floor:** أي `-- dhow:floor X.Y.Z` في migration جديد لازم يبقى `X.Y.Z` صريح، ويساوي tag موجود `vX.Y.Z`، وماكونش أحدث من الإصدار. الاستثناء `0.0.0` (قبل أول release، ADR-0077). في أول release كل الـ migrations بتتفحص.
   - **الملاحظات:** `docs/releases/X.Y.Z.md` و`docs/en/releases/X.Y.Z.md` لازم يبقوا موجودين وفيهم عناوين `##` الأربعة بالترتيب بالظبط، وكل قسم مش فاضي. العناوين هي اللي في `apps/web/Scripts/HelpBuild.mjs`: «أهم التغييرات» و«إصلاحات أمنية» و«إجراءات مطلوبة» و«ما سيتوقف لاحقًا»، وHighlights وSecurity fixes وActions required وDeprecations. الـ `-rc.N` بيستخدم ملاحظات الإصدار المستقر (`X.Y.Z.md`).
   - الأداة بتطبع `kind=` و`previous=` على stdout (للـ `GITHUB_OUTPUT`) وكل فشل على stderr، وبتخرج بـ 1 لو فيه أي فشل.
   - البوابة مابتستوردش `Database/Migrations` لأن `internal` في Go مابتتستوردش من `deploy/`، وبتقرا سطرين `-- dhow:` بس.
4. **`release-gates.yml`** (workflow منفصل بـ `workflow_call` و`workflow_dispatch`، لأن `release.yml` كبر): بيتأكد إن الـ ref tag، وإن `ci.yml` عدّى على نفس الـ commit **وفيه job `Upgrade (` ناجح** (ADR-0125، بـ `actions: read`)، وبيشغّل البوابة، وبيبني الـ body. في `release.yml` الـ job `gates` هو `needs` لـ `git-image` و`deploy-ssh-image` و`deploy-compose-image` (أول الـ jobs)، فمفيش صورة بتتدفع لو بوابة فشلت، وكمان `needs` لـ `publish-binaries`. ماحدش بيحط قيمة من `${{ }}` جوه `run:`: كله من `env:`.
5. **حزمة Compose** `dhow-compose_<الإصدار>.tar.gz` (قرار 6): مجلد `dhow-compose_<v>/` فيه `compose.yaml` و`init.sh` (0755) و`.env.example` و`LICENSE`. `dist.sh` بيبدّل النص `ghcr.io/khaymah/dhow:latest` بـ `DHOW_PINNED` (`registry/name@sha256:<64 hex>`) ويفشل لو النص مش موجود أو لو فضل `:latest` بعد التبديل. الحزمة بتتبني لما `DHOW_PINNED` يتحدد (ولو `DIST_COMPONENTS` مش محدد)، فـ `make dist` المحلي من غيره زي ما كان. الأرشيف reproducible (نفس `tar --sort=name` و`gzip -n`)، وبيدخل في `SHA256SUMS` الموقّع بـ cosign والـ SBOM والـ provenance زي باقي الأرشيفات من غير تغيير.
   - **الـ digest:** الـ job `image` بقى بيطلّع `digest`، و`binaries` بقت `needs` ليه، ومنه `DHOW_PINNED` في البناء والبناء التاني (فحص byte by byte) وفحص الأرشيفات (الـ digest في الملف ومفيش `:latest` و`init.sh` تنفيذي).
   - **`verify-compose`:** بيتحقق من `SHA256SUMS` بـ `cosign verify-blob` زي ما الوثائق بتقول للمستخدم، وبيشغّل `deploy/smoke.sh` بالحزمة (`DHOW_SMOKE_BUNDLE`) على صورة الإصدار بالـ digest من ghcr. `publish-binaries` مابينشرش من غيره.
   - ملف `deploy/compose/compose.yaml` في الـ repo بيفضل بـ `:latest` للتطوير والـ `make smoke`، والتثبيت بالـ digest بيحصل في الحزمة بس.
6. **الوثائق:** `docs/install/compose.md` و`README.md` (والإنجليزي) بقوا «نزّل الحزمة وتحقق منها» (`cosign verify-blob` و`sha256sum --check`)، والترقية بحزمة جديدة بتبدّل `compose.yaml` وتسيب `.env` و`secrets/`. ملف `0.1.0.md` بالنسختين على القالب (الأقسام الفاضية بتقول «لا يوجد» صراحة).

7. **التشديد بعد المراجعة (سلسلة التوريد):**
   - **الـ shell:** `release.yml` و`release-gates.yml` فيهم `defaults.run.shell: bash` (يعني `-eo pipefail`). نتيجة البوابة بتتكتب في ملف، والخطوة بتفشل بحالة الأداة نفسها، وبعدها بس الملف بيتضاف لـ `$GITHUB_OUTPUT`. كان `| tee` بيخلّي الخطوة خضرا حتى لو البوابة فشلت. اختبار `deploy/release/workflows` بيتأكد من الـ `defaults` ومن إن أي سطر بيشغّل أدوات `deploy/release/` مافيهوش `|`.
   - **بوابة CI:** الـ run لازم يكون من نفس الـ repo، وعلى branch `main`، وحدثه `push` أو `workflow_dispatch`، وفيه job `Upgrade (` ناجح. البوابة بتلف على كل الـ runs الناجحة للـ sha مش أول واحد بس. وكمان الـ commit لازم يكون ancestor لـ `origin/main` (`git merge-base --is-ancestor`).
   - **الـ tag بالاسم الكامل:** الأدوات بتحل `refs/tags/<tag>^{commit}`، وبتفشل لو مش هو `GITHUB_SHA` (الـ flag `-sha`)، وكل `git log` و`diff` و`show` بتستخدم `refs/tags/...`. فـ branch اسمه زي الـ tag أو tag اتنقل مابيخدعوش الأدوات.
   - **الـ migrations:** `--no-renames -z` (الـ rename بيتحسب إضافة وحذف، والأسماء غير الـ ASCII بتتقرا)، وأي migration معدّل أو محذوف من الـ tag السابق بيفشّل البوابة. قراءة `-- dhow:phase` و`-- dhow:floor` في `deploy/release/directives` بنفس منطق `Splitter.go` (سطر سطر، في الـ header قبل `-- +goose Up`)، وأي سطر `-- dhow:` في الـ header مش مطابق بالظبط لتوجيه معروف بيفشّل (`-- dhow:floor 0.1.0 x`). الاستيراد المباشر من `apps/server/internal` ممنوع بقاعدة `internal`، فاختبار `DirectivesParity_test.go` في حزمة `Migrations` بيعدّي كل ملفات `testdata/compat` وكل الـ migrations على المحلّلين ويقارن الـ phase والـ floor.
   - **الـ changelog:** `git log -z`، وحذف أحرف Cf (زي U+202E)، وكسر الروابط (`://` و`www.` بعدهم zero-width space) وكسر `#123` و`org/repo#123`.
   - **الوثائق و`verify-compose`:** `cosign verify-blob --certificate-identity` بالهوية الكاملة لنفس الإصدار (مش regexp)، و`sha256sum --check --strict`.
   - **`verify-compose` و`smoke.sh`:** في وضع الحزمة `DHOW_IMAGE` مابيتعملوش export (بيتلغي لو موجود)، والـ smoke بيتأكد إن `docker compose config --images` بيرجّع الـ digest المثبّت في الحزمة بالظبط.
   - **`sign-binaries`:** بيفشل لو الملفات في `dist/` غير الأرشيفات اللي في `SHA256SUMS` (وهو نفسه).
   - **حماية الـ tags:** حماية الـ tags (ruleset بيحدد مين يقدر يعمل `v*`) إعداد عند المالك في GitHub، مش بيتعمل من الكود. لازم يتفعّل قبل أول tag، لأن البوابات بتحمي من الغلط مش من مهاجم عنده صلاحية كتابة.
   - **قبول مخاطرة:** الصورة بتتدفع بالوسم `:<version>` و`:latest` وبتتوقّع في job `image` قبل ما `verify-compose` و`verify-install` يخلصوا. اتساب كده لأن تحريك `:latest` لـ job النشر محتاج `packages: write` وlogin في الـ job اللي عنده `contents: write`، وده توسيع صلاحيات أكبر من الخطر: الـ digest في الحزمة ثابت ومتوقّع، ومفيش حاجة بتنزّل الحزمة بتعتمد على `:latest`. لو فشل `verify-compose` بعد الدفع، الـ release مابيتنشرش، لكن الصورة بتفضل في ghcr لحد ما تتمسح يدويًا.
   - **R11 (الـ Upgrade job):** `deploy/ci/changed-areas.sh` بيرجّع `upgrade=true` لأي حدث غير `pull_request`، يعني كل `push` على `main` وكل `workflow_dispatch` بيشغّلوا job الترقية. فمفيش حالة «push اتخطّى الـ Upgrade» اليوم. لو الملف اتغيّر بعدين وبقى بيتخطّاه، يبقى على مدير الإصدار يشغّل `ci.yml` يدوي على `main` عند الـ commit قبل الـ tag.

## البدائل اللي اترفضت
- **ملفات `compose.yaml` و`init.sh` منفصلة كـ assets:** التحقق من كل ملف لوحده أطول، والـ tarball بيدخل في نفس مسار الـ `SHA256SUMS`.
- **الاستمرار في `--generate-notes`:** مفيهوش تجميع، وبيحط عناوين الـ PRs زي ما هي من غير تنضيف.
- **استيراد قواعد الـ migrations من `apps/server/internal`:** ممنوع بقاعدة `internal`، ونسخ القواعد كان هيعمل مصدرين للحقيقة.
- **البوابات جوه `release.yml`:** الملف عدّى 700 سطر. الـ workflow المنفصل بيتجرّب لوحده بـ `workflow_dispatch` على tag.
- **ربط الصورة بالـ tag (`dhow:0.1.0`) في الحزمة:** الـ tag بيتنقل، والـ digest لا.

## التبعات
- **الـ `-rc.N` محتاج ملاحظات الإصدار المستقر** (`X.Y.Z.md`) قبل الـ tag. التجربة على fork بـ `v0.1.0-rc.1` بتعدّي بملف `0.1.0.md` الموجود، لكن `v0.0.1-rc.1` محتاج `0.0.1.md`.
- **tag على commit ماعدّاش عليه الـ CI (وjob الترقية) بيتوقف.** تشغيل `ci.yml` يدوي على الـ commit الأول (Actions ← CI ← Run workflow).
- ملاحظات الإصدار في `docs/` بتتولّد منها المساعدة (`pnpm gen:help`)، فأي تعديل فيها بيتبعه تحديث ملفات `Core/Help/Generated/`.
- الـ tag التجريبي على fork (قبول M10.2) محتاج صلاحيات ما ليش فيها: ماتجرّبش من الـ agent. اللي اتجرّب محليًا: اختبارات الوحدة بمستودع git مؤقت لكل بوابة (إيجابي وسلبي)، و`dist.sh` بحزمة reproducible، و`docker compose config` على الحزمة المفكوكة.

## اللي لسه
- أول tag تجريبي على fork والـ release workflow بالكامل (الصور والتوقيع و`verify-compose`).
- `make smoke` بالحزمة اتجرّب في الـ CI بس: بناء الصورة محليًا فشل بـ 429 من Docker Hub.
- `dhow-release.json` و`targets.json` والـ feed في M10.3.
