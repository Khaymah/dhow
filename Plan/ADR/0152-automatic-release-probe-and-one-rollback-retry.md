# ADR-0152: فحص تلقائي للإصدار `unknown` بعد انتهاء القفل، ومحاولة رجوع واحدة تانية بعد الفشل

- **الحالة:** مقبول.
- **التاريخ:** 2026-12-14
- **بيكمّل:** [ADR-0095](0095-deploy-failure-reasons-unknown-state-and-target-check.md) (الحالة `unknown` وفحص الهدف) و[ADR-0097](0097-manual-group-rollback-and-redeploy.md) (الرجوع اليدوي) و[ADR-0101](0101-deploy-interrupted-reason.md) (`DEPLOY_INTERRUPTED`).
- **بينفّذ:** قرار Sabry في [ADR-0149](0149-accepted-risk-decisions-m9.md) على الصفين R14-6 وR14-7 في §16.3.

## السياق
- لما الـ runner بيقع بعد ما خطوة النشر بدأت تغيّر حاجة، الـ job بيبقى `lost` بالسبب `DEPLOY_INTERRUPTED` والإصدار `unknown`. الحقيقة (السيرفر على القديم ولا الجديد) ما بتتكتب غير لما حد يضغط «افحص الهدف» أو ينزل نشر جديد (ADR-0095 بند 3). يعني إصدار ممكن يفضل `unknown` أيام لو محدش لمس الهدف.
- لما الرجوع اليدوي بيفشل على سيرفر، المجموعة بتبقى `rollback_failed` وبيتسجّل حدث بخطورة عالية، ومفيش أي محاولة تانية (ADR-0097 بند 8). Sabry قرر إن محاولة واحدة تانية بعد انتظار بتستاهل، لأن أغلب أسباب الفشل مؤقتة (انقطاع شبكة، فحص صحة اتأخر).

## القرار
### R14-6: فحص تلقائي مرة واحدة بعد انتهاء القفل
1. مفيش منطق اكتشاف جديد: الفحص التلقائي هو نفس الـ synthetic run من نوع `check` اللي بيشغّله زرار «افحص الهدف»، وبيكتب الحقيقة بنفس `writeTruth` (سببه `ok` و`current` = `verified` بس). أي حاجة أقل من كده بتفضل `unknown`، ومفيش افتراض نجاح.
2. الاستحقاق (`ClaimUnknownReleaseProbes`): إصدار `unknown` عدّى على `FinishedAt` بتاعه `ProbeLockExpiry` (= `jobspec.DeployLockTTL` + دقيقة، يعني 31 دقيقة؛ القفل البعيد بيعيش `LockTTL` بعد آخر نبضة من الـ runner الميت). الثابت اتنقل لـ `jobspec` عشان الخادم والمحرك يقرّوه من مكان واحد، ومحرك `deployrelease` بقى بيشاور عليه.
3. الحدود: محاولة واحدة لكل إصدار. وإعادة المحاولة بس لو المحاولة اللي فاتت ماوصلتش لجواب: مفيش فحص وصل بعد `ProbedAt`، أو الفحص كان `unreachable` أو `locked`. بعد `ProbeRetryAfter` (15 دقيقة)، وبحد أقصى `ProbeMaxAttempts` (4). أي جواب تاني (`ok` اتكتب، أو `diverged` أو `disk_low` أو `auth_failed` أو `host_key_mismatch`) بيوقف المحاولات، لأن تكرار الفحص مش هيغيّر النتيجة، وبيحتاج إنسان.
4. بيتخطى: الإصدار اللي بعده إصدار تاني على نفس الهدف (النشر ده اكتشف الحالة بـ `settleOlderUnknown`)، والبيئة الموقوفة، والهدف المحذوف.
5. أكثر من replica: الاستحقاق والـ claim جملة SQL واحدة (`UPDATE ... FROM (SELECT ... FOR UPDATE SKIP LOCKED)`) بتزوّد `ProbeAttempts` وتكتب `ProbedAt` في نفس الجملة، فمحدش غير واحد بياخد الإصدار. وكمان `StartSynthetic` بيرجّع الـ run الشغّال بدل ما يعمل تاني.
6. التسجيل: نفس الحدث `deployment.target_check_requested` بدون `ActorUserID` وبـ `Trigger: automatic` و`Number` (رقم المحاولة)، ونتيجة الفحص بتطلع بالأحداث المعتادة (`deployment.target_checked` و`deployment.release_repaired`).

### R14-7: محاولة رجوع تلقائية واحدة تانية
1. الفشل الأول بيتسجّل زي ما هو (المجموعة `rollback_failed` وحدث الخطورة العالية). ماينقلبش حاجة ولا بيتخبّى.
2. بعد `RollbackRetryAfter` (دقيقة) بيشغّل داو رجوع جديد لنفس الإصدار (`ClaimRollbackRetries` ثم `StartSynthetic` من نوع `rollback`) بنفس مدخلات فحص الصحة المحفوظة على صف الفشل، بتشغيل `TriggeredByUserId` فيه فاضي، وبيتسجّل `deployment.rollback_requested` بخطورة عالية و`Trigger: automatic` و`Number: 2` و`From` (رقم إصدار الرجوع اللي فشل).
3. مرة واحدة بس، ومفيش loop: العمود `RollbackRetriedAt` على صف الفشل بيتكتب في نفس جملة الـ claim (ذرّية بين الـ replicas)، والاستحقاق بيشترط إن الـ run بتاع الصف اتطلب من مستخدم (`TriggeredByUserId` مش فاضي). فمحاولة داو التلقائية اللي بتفشل ماتتعاد أبدًا والمجموعة بتفضل `rollback_failed` ومحتاجة إنسان.
4. الرجوع بيتخطى: الفشل اللي عدّى عليه `RollbackRetryWindow` (15 دقيقة، عشان control plane واقع ساعات ما يرجّعش الهدف فجأة بعدها)، ولو بدأ إصدار تاني بعده على الهدف، والبيئة الموقوفة، ولو الإصدار المطلوب الرجوع إليه ما بقاش نشر ناجح.
5. الانهيار بين المحاولتين: حالة الفشل في الـ DB، فأي replica بعد إعادة التشغيل بتلاقيها وتعمل المحاولة الواحدة لو لسه جوه النافذة. ولو الـ process وقع بعد الـ claim وقبل ما الـ run يتسجّل، المحاولة بتضيع ومابتتعادش: **اختيار آمن**: محاولة ضايعة أحسن من محاولتين، والمجموعة بتفضل `rollback_failed` وبيتدخل إنسان زي الوضع الحالي.

### مشترك
- `StartSynthetic` بقى بيقبل `Automatic` في `SyntheticRequest`: من غير principal، والـ actor بيتسجّل `dhow`، ومن غير حصة الفحص لكل مستخدم. الحقل داخلي بس: مفيش مسار API بيحدده، والـ Controller ما بيبعتوش أبدًا.
- migration `00100` (expand): ثلاثة أعمدة على `"DeploymentReleases"`: `"ProbeAttempts"` (`DEFAULT 0`) و`"ProbedAt"` و`"RollbackRetriedAt"` (nullable).
- حلقة `RunRecovery` كل `RecoveryInterval` (30 ثانية) على كل replica، وبتتشغّل من `App/Server.go`. مفيش إعداد جديد ولا endpoint جديد.
- مفيش حدث audit جديد ولا مفتاح جديد في الـ allowlist (`Trigger` و`Number` و`From` موجودين).

## النتيجة
- إصدار `unknown` بسبب `DEPLOY_INTERRUPTED` بيتحقق منه الخادم لوحده بعد 31 دقيقة من غير ما حد يلمس الهدف، والنتيجة بتتكتب بالقاعدة نفسها المثبّتة في ADR-0095.
- فشل رجوع بسبب مؤقت بيتصلّح بمحاولة واحدة من غير تدخل، وفشل ثابت بيفضل `rollback_failed` وبيظهر لإنسان بحدثين بخطورة عالية بدل واحد.
- الاختبارات (E2E على قاعدة بيانات حقيقية في `Modules/Pipelines/Test/E2E/ReleaseRecovery_test.go` و`ReleaseRecoveryRollback_test.go`): `TestAnInterruptedReleaseIsNotProbedWhileItsRemoteLockCanStillBeHeld`، `TestAnInterruptedReleaseIsProbedOnceTheLockExpiredAndTheRealStateIsWritten`، `TestReplicasProbeAnInterruptedReleaseOnlyOnce`، `TestAProbeThatCannotReachTheServersIsRetriedUntilTheLimitThenLeftToAPerson`، `TestAProbeThatReadAnAnswerIsNotRepeatedEvenWhenNothingWasRepaired`، `TestAProbeThatNeverRanIsRetriedAfterTheBackoff`، `TestAnUnknownReleaseWithANewerReleaseOrAPausedEnvironmentIsNotProbed`، `TestAFailedManualRollbackIsRetriedOnceAfterTheBackoffAndTheRetryCanSucceed`، `TestARetryThatAlsoFailsLeavesTheGroupRollbackFailedForAPersonAndNeverLoops`، `TestARollbackRetryIsNeverStartedTwiceByReplicasOrAfterARestartBetweenTheAttempts`، `TestAClaimedRetryThatDiedBeforeItsRunStartedIsNotRepeated`، `TestARetryIsLeftToAPersonWhenTheFailureIsOldWhenSomethingNewerRanOrTheEnvironmentIsPaused`.

## المخاطر المتبقية
- لو ما فيش runner بيستلم الفحص أكتر من 45 دقيقة (4 محاولات × 15 دقيقة)، المحاولات بتخلص من غير فحص فعلي والإصدار يفضل `unknown` لحد نشر جديد أو «افحص الهدف» يدوي. الاختيار ده بدل ما نتتبّع حالة الـ run لكل محاولة، وده لو اتطلب يتضاف.
- إعادة تشغيل `rerun-failed` لـ job اتصلّح إصداره بالفحص بترجع `RELEASE_CONFLICT` (نفس سلوك الفحص اليدوي النهارده)، والحل نشر جديد.
- الفحص التلقائي بيمرّ على بوابة البيئة زي أي فحص، فبيئة بمراجعين ممكن الـ run يستنى عند البوابة وتتحرق المحاولات (نفس حد الـ 4).

## البدائل اللي اترفضت
- **فحص من داخل الـ reconciler جوه معاملة:** `StartSynthetic` بيفتح معاملته وبيحجز run، وده مايتحطّش جوه معاملة تانية.
- **إعادة الرجوع بحلقة لحد النجاح أو عدد محاولات أكبر:** «الرجوع عن الرجوع» بيكرر نفس الخطأ، والقرار صريح بمحاولة واحدة.
- **علامة في الـ run بدل شرط المستخدم:** كانت محتاجة عمود جديد على `PipelineRuns` ومنه تغيير لكل المسارات، والشرط الحالي بيطلع من بيانات موجودة وبيمنع الحلقة لنفس السبب.
- **تتبّع الـ run لكل فحص عشان نعيد بس لو ما اشتغلش:** قصة أكبر بكتير من اللي اتطلب، ومحدودة بالحد الأقصى للمحاولات.

## بعد المراجعة الأمنية
- **إعادة الرجوع بتفحص صاحب الطلب تاني:** المحاولة الوحيدة التلقائية كانت بتشتغل بسلطة طلب قديم. دلوقتي قبل ما تبدأ بيتأكد إن المستخدم اللي طلب الرجوع اليدوي اللي فشل لسه موجود وغير معطّل، ولسه عضو في المؤسسة، ولسه `policy.Can` بتسمح له بـ `DeploymentRollback` على المشروع (بدور المؤسسة وربطات دور المشروع زي الرجوع اليدوي). لو لأ، المحاولة بتتخطّى والمجموعة بتفضل `rollback_failed` وتتسجل في اللوج بنفس طريقة باقي التخطّيات، ومابتتعادش لأن العلامة اتحجزت. التحقق من العامل الثاني (MFA) مش بيتطبّق هنا لأنه مرتبط بجلسة.
