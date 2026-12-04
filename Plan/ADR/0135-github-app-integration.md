# ADR-0135: تكامل GitHub App

- **الحالة:** مقبول.
- **التاريخ:** 2026-12-03
- **بيقفل:** القرارين 14 و16 في [`Plan/M4-Pipelines.md`](../M4-Pipelines.md) (M4.5).
- **بيرتبط بـ:** [ADR-0072](0072-webhooks-and-git-credentials.md) (الـ webhooks)، [ADR-0074](0074-git-connection-oauth-for-setup-deploy-keys-for-access.md) (ربط Git)، [ADR-0082](0082-sealer-users-move-to-the-envelope.md) (التشفير المغلّف).

## السياق
- داو محتاج يقرا تعريف الـ pipeline من GitHub، ويستقبل أحداثه، ويكتب نتيجة الـ run عليه، ويعمل checkout للمستودع الخاص. من غير توكن شخصي ولا deploy key يضيفه المستخدم.
- GitHub App بيدّي ده بصلاحيات صغيرة ومحصورة. والـ installation ids متسلسلة، فأي مؤسسة على نفس السيرفر ممكن تحاول تربط installation مؤسسة تانية.

## القرار

### القرار 16: من غير مكتبات
- مفيش `go-github` ولا `ghinstallation` ولا مكتبة JWT. الـ API calls قليلة (حوالي 12 مسار)، والـ JWT هو RS256 من الـ standard library (`crypto/rsa` و`crypto/sha256`).
- الـ JWT: `iss` هو رقم الـ App، و`iat` قبل الوقت بدقيقة، و`exp` بعده بـ 9 دقايق. المفتاح PKCS1 أو PKCS8 وRSA بـ 2048 bit على الأقل، وغير كده مرفوض.
- كل الـ calls من `internal/netguard` بـ timeout، والـ rate limit من GitHub (`Retry-After` أو `X-RateLimit-Reset`) بيتحوّل لـ `429` عندنا بنفس الانتظار، ومابنعيدش المحاولة قبله. الـ header `X-GitHub-Api-Version` هو `2022-11-28` (لسه مدعوم). نسخة `2026-03-10` موجودة في توثيق GitHub، وترقيتها قرار منفصل بعد اختبار على GitHub حقيقي.
- الـ bodies اللي بنرسلها `map[string]any` عشان أسماء الحقول `snake_case` زي ما GitHub عايزها. وhook الـ JSON tags بيمنع غير PascalCase، فالـ decode بيستخدم tags زي `Full_name` (الـ decoder مابيفرّقش بين الحروف الكبيرة والصغيرة).

### القرار 14: تقارير الحالة
- check run على GitHub، ومفيش `statuses` خالص (الـ App مابيطلبش الصلاحية).
- check واحد لكل run، اسمه `Dhow` ثابت، و`external_id` هو رقم الـ run و`details_url` رابط الـ run في داو. لو لقينا check بنفس `external_id` بنعدّله (`PATCH`) ومابنكرّرهوش.
- الملخص جملة واحدة عن الحالة (في الانتظار، شغّال، نجح، فشل، اتلغى). مفيش logs ولا annotations ولا أسماء jobs.
- **اختلاف عن الخطة:** الخطة قالت اسم الـ pipeline وأسماء الـ jobs وحالاتها. الـ `commitstatus.Desired` مابيشيلش بيانات الـ pipeline، وتوسيعه بيلمس `Core` والـ Pipelines. اتأجّل. الحقول الإضافية بتتضاف من غير تغيير في الـ adapter.
- `check_run.rerequested` بيتسجّل متجاهَل بالسبب `rerun_not_supported`، لأن Sources مابيقدرش يستدعي Pipelines. إعادة الـ jobs الفاشلة من GitHub لسه.

### الحفظ والأسرار
- جدول `"GitHubApps"` (واحد نشط بس): المفتاح الخاص وسر الـ webhook وclient secret مختومين بـ `Core/Keys` وعمود لكل واحد، بـ `get_byte(col, 0) = 3` CHECK، ومسجّلين في `ValueLocations` عشان `keys rekey`. مفيش رد ولا log ولا حدث بيحمل أي منهم.
- `"GitConnections"` اتضاف له `"AccountLogin"` (اسم الحساب للعرض بس).
- توكن الـ checkout بيتولّد لكل `Start` بـ `POST /app/installations/{id}/access_tokens` بـ `repository_ids` للمستودع ده و`permissions: {contents: read}`، ومابيتخزّنش في أي مكان. ونتأكد من الرد: `contents` يساوي `read`، وأي صلاحية تانية غير `metadata: read` (GitHub بيضيفها دايمًا) ترفض، ومستودع واحد بالظبط. غير كده: `ErrCheckoutScope` والـ run ماتبدأش.
- توكن الـ API للـ installation (للقراية والـ check runs) في الذاكرة بس لحد 50 دقيقة، وبيتمسح لما التطبيق يتشال أو لما GitHub يرفضه (محاولة تانية واحدة بتوكن جديد).

### الربط والحماية من السرقة
- الـ manifest flow والـ install flow بـ `state` عشوائي يتحفظ hash بس منه في `"GitSetupFlows"`، ومربوط بالمستخدم (والمؤسسة في الـ install)، لـ 10 دقايق، ولمرة واحدة. ربطناه بجلسة المستخدم مش بـ cookie، لأن الـ POST أصلًا محتاج جلسة وCSRF. وstate مستخدم أو منتهي أو لمستخدم تاني أو من نوع تاني: `GITHUB_SETUP_INVALID`، ومحاولة مستخدم تاني مابتحرقش الـ state.
- الربط: نبدّل `code` بتوكن المستخدم بـ client secret، ونتأكد إن الـ installation في `GET /user/installations`، ونرمي التوكن. غير كده `GITHUB_INSTALLATION_NOT_YOURS`. والـ installation مربوط بمؤسسة واحدة (unique)، فمحاولة مؤسسة تانية: `GITHUB_INSTALLATION_TAKEN`. والـ installation الموقوف مابيتربطش.
- ربط المستودع بمشروع: `ConnectionId` و`ExternalId` (رقم المستودع في GitHub، مش الاسم، لأن الاسم بيتغيّر). `CloneUrl` بيتبني من اسم GitHub، ولو المشروع مربوط بمستودع تاني: `REPOSITORY_ALREADY_LINKED`.
- صلاحية جديدة `git.connect` للـ Owner والـ Admin. القراءة بـ `project.read`، وقايمة مستودعات الاتصال بـ `project.manage`. والـ App نفسه بـ `instance.settings.manage`.

### الـ webhooks
- مسار واحد `/webhooks/github` بسر الـ App. التحقق على الـ raw body بـ `X-Hub-Signature-256` قبل أي JSON، وبعدين الـ dedupe بـ `X-GitHub-Delivery` (و digest الجسم)، بنفس تصميم ADR-0072. أي توقيع غلط، أو مفيش App، بنفس الـ `401`.
- **الـ sha من المزوّد (القرار 11):** في `push` بنسأل GitHub عن رأس الـ ref. لو `after` مش هو الرأس: الـ delivery بيتسجّل `ignored` بالسبب `superseded` ومابيتعملش run. (الخطة قالت الـ run يتعمل ويبقى `superseded`. اخترنا ما نعملوش أصلًا لأن التشغيل لـ commit قديم هو الخطر نفسه.) والـ `pull_request` بياخد الـ head والـ base وأصل الـ fork من `GET /pulls/{n}` مش من الحدث.
- **حدث `installation`:** مابنصدّقش الحدث. بنسأل `GET /app/installations/{id}` بالـ JWT: 404 يعني `revoked`، و`suspended_at` يعني `suspended`، وغير كده `active`. فحدث مزوّر أو قديم مايغيّرش حاجة. والمشاريع بتظهر `connection_suspended` أو `connection_revoked`.
- لو GitHub مش متاح أو بيرفض (للتحقق من الـ sha): `503` مع `Retry-After`، ومابنسجّلش delivery، فـ GitHub بيعيد الإرسال.
- الأحداث الافتراضية في الـ manifest `push` و`pull_request` و`check_run` (GitHub بيبعت `installation` دايمًا). `installation_repositories` مش مستخدم: المستودع اللي اتشال من الـ installation بيفشل أول طلب ليه بـ 404.

## تعديلات بعد المراجعة الأمنية المستقلة
- **M45-1 (ملكية الـ installation):** `GET /user/installations` بيرجّع التنصيبات اللي المستخدم يقدر **يوصل** لها (مستودعات بيملكها أو متعاون فيها أو عن طريق عضوية مؤسسة)، مش اللي بيديرها. فمتعاون ممكن يسبق صاحب المؤسسة ويربط تنصيبه. دلوقتي لازم كمان إثبات إن المستخدم بيدير صاحب التنصيب: لحساب شخصي، `account.id` بيساوي `id` اللي في `GET /user`. ولمؤسسة، `GET /user/memberships/orgs/{org}` بيرجّع `state=active` و`role=admin`. أي فشل (404 أو 403 أو دور تاني أو pending) بيرفض بـ `GITHUB_INSTALLATION_NOT_YOURS`، ومفيش رجوع للفحص القديم. صلاحية المؤسسة `members: read` اتضافت للـ manifest (حسب صفحة صلاحيات GitHub Apps، المسار ده مسموح لتوكن المستخدم بس بصلاحية Members قراية). أي App اتعمل قبل كده لازم تتضاف له الصلاحية وتتقبل في المؤسسة، ومن غيرها الربط بيترفض (fail closed).
- **M45-2 (المستودع داخل الـ installation):** الربط بقى بيدوّر على رقم المستودع في `GET /installation/repositories` (حد أقصى 500 مستودع)، فمستودع عام بره التنصيب مايتربطش. وتوكن الـ checkout بيطلب `repository_ids` وبنرفض أي رد مش فيه المستودع ده بس، فمستودع اتشال من التنصيب بعد الربط مابيطلعش له توكن.
- **M45-3 (الاسم بيتغيّر):** قراية التعريف بقت بالرقم `GET /repositories/{id}/contents/...`، وعنوان الـ clone بيتبني من الاسم الحالي اللي بيرجّعه GitHub بالرقم وقت إصدار التوكن، والاسم المخزّن بيتحدّث. فاسم قديم بقى لحد تاني مابيتقراش ولا بيتعمله clone. وبعد المراجعة التانية (N1) كل القراية والكتابة (التعريف والـ ref والـ PR والـ check runs وعنوان الـ clone) بتعدّي على `grantFor`: توكن محصور بـ `repository_ids=[id]` وبأقل صلاحيات للعملية، وبنتأكد إنه فيه المستودع ده بس، وبعدين `GET /repositories/{id}` بالتوكن ده بيدّينا الاسم الحالي (وبنحدّث المخزّن). مستودع اتشال من التنصيب بيرجّع 422 من إصدار التوكن فبنقفل (`ErrRepositoryNotInInstallation`): الـ webhook بيتسجّل `repository_not_linked` ومفيش run، والتعريف والـ check بيفشلوا. صفحات توثيق GitHub (اتقرت 2026-12-04) مابتوصفش أي مسار `/repositories/{id}/...` غير الـ listing، فاستعملنا `GET /repositories/{id}` للاسم بس (مسار معروف لكنه مش موثّق في الصفحات اللي قريناها)، وباقي النداءات بالاسم الطازة. تكلفة ده طلبين زيادة لكل عملية.
- **M45-5:** بدء الـ manifest والـ install متحدد بـ 20 طلب في الساعة لكل مستخدم (`Core/RateLimit`)، وصيانة Sources بتقفل (soft) صفوف `GitSetupFlows` المستخدمة والمنتهية للنوعين `manifest` و`install` بس.
- **M45-6:** توكن المستخدم بيتلغي في GitHub بـ `DELETE /applications/{client_id}/token` (Basic بـ client id وsecret) بعد الفحص مباشرة، سواء نجح أو فشل. لو الإلغاء فشل بيتسجّل تحذير من غير التوكن، والتوكن بينتهي لوحده.
- **M45-7:** توكن الـ API المخزّن في الذاكرة بيتمسح لما التنصيب يتوقف أو يتقفل أو يتشال.
- **M45-4 (خطر مقبول):** `project.manage` كفاية لعرض كل مستودعات التنصيب وربط أي واحد منها، فمسؤول مشروع يقدر يوصل لكل مستودع خاص في التنصيب. القرار إن الصلاحية على مستوى التنصيب هي حد الأمان، والوثائق بتقول للمالك يثبّت الـ App على المستودعات اللي داو يشوفها بس.
- **M45-9 (خطر مقبول):** طلب من fork بسياسة `ForkPolicy=automatic` بياخد توكن `contents: read` للمستودع الخاص الأساسي في خطوة الـ checkout. مكتوب في الوثائق، والسياسة الافتراضية موافقة يدوية.

- **N2:** رد 403 من `GET /user/memberships/orgs/{org}` معناه إن توكن المستخدم مالوش `members: read` (App قديم). بيفضل fail closed لكن بكود مستقل `GITHUB_MEMBERS_PERMISSION_MISSING` (409) ورسالة بتقول يمنح الصلاحية ويقبلها على التنصيب، وبيتسجّل تحذير مرة من غير توكن. 404 لسه `GITHUB_INSTALLATION_NOT_YOURS`.
- **N3:** البحث عن المستودع وقت الربط بيعدّي صفحات `GET /installation/repositories` لحد 100 صفحة (10000 مستودع)، وبعدها `GITHUB_REPOSITORIES_TOO_MANY` (fail closed). والقايمة بترجّع أول 500 مع `Truncated` مبنية على `total_count`.
- **معلومة (من غير كود):** صفوف `GitSetupFlows` المقفولة (soft) مابتتمسحش أبدًا (محدودة بالـ limit). و`string(secret)` بيسيب نسخة من client secret في الذاكرة مش بتتصفّر.

## البدائل اللي اترفضت
- **توكن شخصي أو OAuth App:** صلاحيات أوسع بكتير، وبيتربط بمستخدم مش بمؤسسة.
- **تخزين توكن الـ checkout بالساعة:** مابيوفّرش حاجة، وبيزوّد حاجة تتسرّب. التوليد لكل `Start` بيكلّف طلب واحد.
- **cookie للـ state زي الـ OIDC:** بيضيف سطح بدون فايدة هنا، لأن الطلب أصلًا بجلسة وCSRF.
- **`go-github`:** تبعية كبيرة لـ 12 مسار.

## اللي اتقبل
- لحد ما حد يجرّب على GitHub حقيقي، شكل الردود مبني على التوثيق (قُرئ يوم 2026-12-03) وعلى سيرفر وهمي. اختبار `providers` الليلي هو اللي هيثبّت ده.
- اسم الـ check ثابت والملخص جملة واحدة لحد ما `Desired` يشيل بيانات الـ pipeline.
- اسم الحساب في الـ audit بيمر بمفتاح `Name` الموجود في الـ allowlist بدل مفتاح جديد.

## الاختبارات
- `Modules/Sources/Test/Unit/GitHub_test.go`: الـ JWT (RS256 والـ claims والتحقق بالمفتاح العام)، وقبول المفاتيح ورفض الصغير، والتحقق من توقيع الـ webhook.
- `Modules/Sources/Test/E2E/GitHubSetup_test.go`: الـ manifest، وصلاحية الـ App، وربط الـ installation وحالات السرقة (مش بتاعك، ومربوط بمؤسسة تانية، وموقوف، وstate مستخدم أو لمستخدم تاني).
- `GitHubEvents_test.go` و`GitHubProvider_test.go`: الربط، والـ push والـ `superseded` والـ PR والـ fork، والتوقيع الغلط، وحدث `installation`، والـ outage والـ rate limit، وطلب توكن الـ checkout (النطاق من الطلب نفسه) ورفض النطاق الأوسع، وقراية التعريف ورفض المسارات، والـ check run، وحارس الـ SSRF.
- `GitHubLeak_test.go`: مفيش مفتاح ولا سر ولا توكن ولا JWT في أي رد ولا جدول ولا log.
- `App/RouteTable_git_test.go` وقاعدة الـ route table: صف لكل دور على كل مسار جديد.
