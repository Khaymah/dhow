# ADR-0136: ربط GitLab (M4.6): OAuth للتجهيز بس، وproject access token للحالات والتحقق من الرأس

- **الحالة:** مقبول.
- **التاريخ:** 2026-12-03
- **بينفّذ:** الجزء الخاص بـ GitLab من [ADR-0074](0074-git-connection-oauth-for-setup-deploy-keys-for-access.md) (ما اتغيّرش فيه حاجة).
- **بيحسم:** السؤال المفتوح في M4.6 عن طريقة الدخول لـ GitLab API من أجل حالات الـ commit والتحقق من رأس الـ ref (القرار 11 والقرار 14 في [`Plan/M4-Pipelines.md`](../M4-Pipelines.md)).
- **بيرتبط بـ:** [ADR-0082](0082-sealer-users-move-to-the-envelope.md) و[ADR-0088](0088-contract-the-old-sealed-format.md) (ختم القيم)، [ADR-0077](0077-upgrades-migrations-and-update-policy.md) (expand/contract).

## السياق
- ADR-0074 قرّر إن توكن المستخدم مابيتخزّنش، وإن الوصول للمستودع بـ deploy key، وإن الـ webhook موقّع. ماقالش إزاي داو هيبعت حالة الـ commit لـ GitLab ولا إزاي هيتأكد إن الـ sha هو رأس الـ ref، والاتنين محتاجين توكن يفضل بعد ما المستخدم يمشي.
- GitLab بيبعت سر الـ webhook في الترويسة `X-Gitlab-Token` كنص صريح (مفيش توقيع على الـ body)، فالتحقق بيبقى مقارنة سر.
- الـ webhook بيوصل أحيانًا بعد ما الـ ref اتحرّك أو اتمسح، فالتشغيل على sha قديم لازم يتسجّل `superseded` من غير ما يبدأ.

## القرار

| الموضوع | القرار |
|---|---|
| تسجيل التطبيق | صاحب النسخة بس (`instance.settings.manage`) بيسجّل تطبيق OAuth واحد لكل `BaseUrl` في جدول `"GitLabApplications"`. السر مختوم بـ `Core/Keys` (مالك: النسخة)، وللكتابة بس، ومابيرجعش في أي رد. وأي تعديل بيتسجّل في الـ audit بأسماء الحقول من غير قيمها |
| بداية الربط | `POST .../repository/gitlab/start` بيعمل صف في `"GitSetupFlows"` بـ `"Kind"='gitlab_oauth'`: الـ state توكن عشوائي بنخزّن الـ hash بس، وصلاحيته 10 دقايق ولمرة واحدة، ومربوط بالمستخدم والمنظمة والمشروع. والـ PKCE بـ S256 والـ verifier مشتق بـ HMAC من سر التطبيق ومن الـ state، فمفيش حاجة تتخزّن |
| العنوان | `BaseUrl` لازم `https://` باسم DNS من غير بيانات دخول ولا query. وكل نداء خارجي بيعدّي على `internal/netguard` (من غير redirect). والمسار بيتكتب كنص `group/name` أو رقم، ومابيتفسّرش في shell |
| الرجوع | `POST .../repository/gitlab/callback` بياخد `State` و`Code`. صفحة الواجهة `/connect/gitlab/callback` بس بتبعتهم. والـ `redirect_uri` مبني من `DHOW_PUBLIC_URL`، فلو مش متظبط الربط بيقف برمز `GITLAB_PUBLIC_URL_MISSING` |
| فحص التوكن | بعد تبادل الكود، داو بيسأل `/oauth/token/info`: لازم الـ scope `api` وتطبيق داو نفسه، وإلا `GITLAB_SCOPE_MISSING` (422) قبل ما أي حاجة تتعمل. ولازم المستخدم يكون Maintainer أو أعلى على المشروع، وإلا `GITLAB_PROJECT_ACCESS` |
| اللي بيتعمل في GitLab | deploy key للقراءة بس (`can_push=false`) بمفتاح مخصوص للمستودع، وwebhook للـ push والـ tag push بسر مخصوص (أحداث الـ merge request مقفولة). لو الحفظ في قاعدة البيانات فشل بعد كده، داو بيحاول يمسح الاتنين من GitLab |
| توكن المستخدم | بيتلغي في GitLab (`/oauth/revoke`) قبل ما الرد يترجّع، حتى لو الربط فشل. ومابيتكتبش في قاعدة البيانات ولا log ولا event ولا إشعار ولا `JobSpec` ولا `SealedSecrets` |
| الحالات والتحقق من الرأس | **القرار:** project access token بدور Developer وscope `api`، بينعمل بتوكن المستخدم أثناء الربط، ومدته 364 يوم. بيتخزّن مختوم بـ `Core/Keys` (مالك: المشروع) في `"Repositories"."ApiTokenSealed"` ويتفتح بس لنداء الحالة والتحقق من الرأس. ما بيتبعتش للـ runner أبدًا |
| تجديد التوكن | الصيانة كل ساعة بتجدّد أي توكن باقي على انتهائه 30 يوم أو أقل، بـ `POST /projects/:id/access_tokens/self/rotate` (من غير توكن مستخدم)، ومتحمية بـ lease: كل صف بيتاخد بـ `UPDATE ... WHERE "Id" IN (SELECT ... FOR UPDATE SKIP LOCKED)` بيكتب `"ApiTokenRenewingUntil"` (مدته `GitLabRenewLease` = 10 دقايق)، فنسختين من السيرفر مايجدّدوش نفس الصف. والتجديد بيشتغل بس لما `Maintain` ماتخطّتش (الـ advisory lock). السبب إن تدوير توكن اتدوّر قبل كده بيخلّي GitLab يلغي عيلة التوكن كلها. وأول ما GitLab يرد بالتوكن الجديد، بيتختم ويتخزّن في نفس اللحظة (من غير ما ينتظر إلغاء الطلب) |
| لو التوكن بقى مش صالح | 401 أو 403 من التجديد أو من فحص الرأس أو من إرسال الحالة، أو فشل الحفظ بعد تدوير ناجح، بيحط `"ApiTokenLostAt"` والمستودع بيظهر بحالة `gitlab_token_lost` في الـ API والواجهة، ويتسجّل حدث audit `project.repository_token_lost` من غير فاعل، وبيتوقف أي استعمال أو إعادة محاولة للصف لحد ما يتفصل ويتربط من جديد |
| لو GitLab مارضيش بالتوكن وقت الربط | الربط بيكمّل بدونه (`CommitStatuses=false`): مفيش حالات commit ومفيش تحقق من الرأس، والـ checkout بيحسم بعدين زي المستودع العام. ده مش خطأ |
| الـ webhook | `/webhooks/gitlab/<HookId>`. السر في `X-Gitlab-Token` بيتقارن بعد SHA-256 للاتنين بـ `subtle.ConstantTimeCompare`، والترويسة لازم تيجي مرة واحدة، والغلط أو الناقص `401 WEBHOOK_REJECTED` بلا أي أثر. رقم التسليم من `X-Gitlab-Event-UUID` وإلا hash الـ body |
| الـ sha مش رأس الـ ref | قبل التسجيل، داو بيسأل GitLab عن رأس الفرع أو الوسم. لو الـ sha مختلف أو الـ ref اتمسح: `ignored` بسبب `superseded` ومفيش تشغيل (القرار 11). ولو GitLab ماردش (500 أو 429 أو مهلة): `503` مع `Retry-After` ومفيش تسجيل، فالـ sender يعيد الإرسال. ولو رد 401 أو 403 فالتوكن مش صالح: التسليم بيتقبل من غير فحص الرأس، وبيتسجّل السبب `head_check_skipped` في عمود `"Note"` على صف التسليم، والمستودع بيتحط `gitlab_token_lost`. والفحص بيحصل بعد البحث عن التسليم المكرر، فالتكرار مابيكلّفش نداء لـ GitLab |
| قراءة تعريف الـ pipeline والـ checkout | بنفس مسار Git العام: مهمة discovery بالـ deploy key على runner، مش بنداء GitLab API. فـ `FetchFile` بيرجّع `ErrUnsupported`، وموديول الـ Pipelines بيعامل `gitlab` زي `generic` في الاكتشاف والـ checkout |
| الربط اليدوي | `POST .../repository/gitlab/manual` لسيرفر مفيش له تطبيق: داو بيعمل المفتاح والسر ويرجّع المفتاح العام وعنوان الـ webhook وسره مرة واحدة، والمستخدم بيضيفهم بإيده. مفيش نداء لـ GitLab ومفيش حالات ولا تحقق من الرأس. وتدوير المفتاح والسر بالأوامر العادية |
| بعد الربط | المستودع المربوط بـ OAuth مابيتدوّرش مفتاحه ولا سره من داو (`REPOSITORY_MANAGED_BY_PROVIDER`، 409)، لأن المفتاح والـ hook عند GitLab. والـ `PUT` على المستودع مابيغيّرش مزوّد مستودع GitLab. وفصل المستودع بيمسح التوكن من الجدول |
| الفصل | داو بيحاول يلغي توكن المشروع من GitLab (`DELETE /personal_access_tokens/self`) عند الفصل، وعند فشل الربط (`undo`)، وبأقصى جهد: لو فشل بيتكتب log. وداو **مابيمسحش** المفتاح والـ webhook من GitLab عند الفصل. المستخدم بيمسحهم بإيده، والوثائق بتقول كده |
| مضيف SSH | في وضع OAuth مضيف `ssh_url_to_repo` لازم يساوي مضيف `BaseUrl`، وإلا `VALIDATION_FAILED` قبل ما أي حاجة تتعمل في GitLab. سيرفر GitLab ذاتي الاستضافة بـ `gitlab_ssh_host` منفصل بيستعمل الربط اليدوي |
| الشروط الإلزامية | التوكن اللي مفيش له `application.uid` أو uid مختلف بيترفض `GITLAB_FLOW_INVALID`، والـ limiter إلزامي (`NewService` بيفشل من غيره) |

## البدائل اللي اترفضت
- **تخزين توكن المستخدم:** بيكسر ADR-0074، وبيربط الحالات بحساب شخص ممكن يسيب الشركة.
- **توكن شخصي أو project token يدوي يلصقه المستخدم:** بيزوّد خطوة ويسهّل لصق توكن بصلاحيات أوسع من المطلوب. وOAuth بيعمله تلقائي ومحدد.
- **deploy token بدل project token:** مابيدخلش على الـ API (مابيقدرش يبعت commit status ولا يقرا الفروع)، فمايغطّيش المطلوب.
- **الحالات والتحقق بتوكن التطبيق (`client_credentials`):** GitLab مابيدّيش التطبيق صلاحية على مشروع بعينه من غير مستخدم.
- **قراءة ملف الـ pipeline من GitLab API:** بتحتاج توكن في كل قراءة وبتكرر منطق مسار الـ checkout اللي بيعمل نفس الشغل بـ deploy key، ومعاه التحقق من إن الـ commit على الـ ref.
- **تخزين تطبيق OAuth في إعدادات السيرفر (`InstanceSettings`):** بيحتاج مجموعة إعدادات بتتحمّل بالكامل وبتتوزّع على كل نسخة، والتطبيقات لكل `BaseUrl` ومحتاجة فهرس فريد ومسح منفرد. جدول مخصوص أبسط، ومسجّل في جداول الـ rekey.
- **خطوة تأكيد تانية (second factor) لإدارة التطبيق:** الصلاحية صاحب النسخة بس وبتتسجّل في الـ audit. وأي إدارة سر تانية في الإعدادات بنفس المستوى. ممكن تتضاف بعدين لو الإدارة طلبت.
- **أحداث الـ merge request:** مؤجّلة (القرار في M4.7). الـ webhook مسجّل من غيرها.

## اللي اتقبل
- لو التوكن اتلغى أو انتهى من GitLab وماتجددش، الحالات والتحقق من الرأس بتقف، والمستودع بيظهر `gitlab_token_lost` ويتسجّل audit. الحل إن المستخدم يفصل المستودع ويربطه من جديد.
- تدوير المفتاح والسر في الربط بـ OAuth معناه فصل وربط من جديد.
- الـ project access token بيظهر في GitLab باسم `dhow` وعضو بوت. وللمؤسسات اللي سياستها بتمنعه، الربط بيشتغل بدونه بدرجة أقل.
- ربط GitLab محتاج `DHOW_PUBLIC_URL`.

## الاختبارات
- `Modules/Sources/Test/Unit/GitLab_test.go`: التحقق من السر (غلط، ناقص، مكرر، بادئة، لاحقة)، ورقم التسليم، وتحليل الأحداث.
- `Modules/Sources/Test/E2E/GitLab*_test.go` ضد GitLab مزيّف بـ `httptest` (TLS): التطبيق للكتابة بس وبصلاحية صاحب النسخة، والربط الكامل وإلغاء التوكن وبحث في قاعدة البيانات والـ logs عن أي سر، والـ scope والصلاحية والأخطاء والـ rate limit، والـ state (مرة واحدة ومربوط وبينتهي)، والـ webhook (401 و`superseded` و503)، والحالات، وتجديد التوكن، وتنضيف GitLab عند فشل الحفظ، والمسار اليدوي، وحجب العناوين الخاصة.
- `Modules/Pipelines/Test/E2E/GitLabCheckout_test.go`: التشغيل على مستودع GitLab بيستعمل الـ deploy key بس، ومفيش توكن في الـ `JobSpec` ولا في الـ bundle بعد فتحه.
- `App/RouteTable_test.go`: صف لكل مسار جديد ولكل دور، و`SealedValues_test.go` للعمودين الجداد.
- `GitLabProvider_test.go` على GitLab حقيقي (GitLab.com وGitLab CE) من workflow `providers`، وبيتخطّى لما المتغيرات مش موجودة.
