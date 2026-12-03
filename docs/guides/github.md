[English](../en/guides/github.md)

# ربط GitHub

يتصل داو بـ GitHub عبر GitHub App واحد يخص السيرفر. بعد إنشائه تربط كل مؤسسة في داو حسابها في GitHub بتثبيت (installation) لهذا التطبيق، ثم تربط مشاريعها بمستودعات هذا الحساب. لا يحتاج الأمر إلى توكن شخصي، ولا إلى deploy key، ولا إلى webhook تضيفه بيدك.

## إنشاء التطبيق

يقوم بهذه الخطوة مالك السيرفر مرة واحدة، من «إعدادات السيرفر» ثم «مزوّدو Git». الصلاحية المطلوبة `instance.settings.manage`.

```http
POST /api/v1/instance/git-providers/github/manifest
```

```json
{"Name": "dhow-acme", "Organization": ""}
```

يرد داو بعنوان النشر `PostUrl` وبملف `Manifest`. ترسل الواجهة الملف إلى GitHub، فيعرض GitHub صفحة تأكيد، ثم يعيد المتصفح إلى داو ومعه `code`. بعدها تستدعي الواجهة:

```http
POST /api/v1/instance/git-providers/github/manifest-callback
```

```json
{"Code": "<code-from-github>", "State": "<state-from-the-redirect>"}
```

- الحقل `Organization` اختياري. اتركه فارغًا لإنشاء التطبيق على حسابك الشخصي، أو اكتب اسم مؤسسة في GitHub لإنشائه عليها.
- يطلب الملف الصلاحيات التالية فقط: `contents: read` و`metadata: read` و`pull_requests: read` و`checks: write`، ومعها صلاحية المؤسسة `members: read` لقراءة دور المستخدم عند الربط. لا يطلب `statuses` ولا أي صلاحية كتابة على الكود.
- الأحداث المشتركة: `push` و`pull_request` و`check_run`. أما `installation` فيرسله GitHub دائمًا.
- يستبدل داو الـ `code` بالمفتاح الخاص وسر الـ webhook وسر العميل، ويحفظها مشفّرة بـ `Core/Keys`. لا يظهر أي منها في رد أو سجل أو حدث، والرد يحتوي `AppId` و`Slug` و`InstallUrl` فقط.
- الـ `State` يُستعمل مرة واحدة وينتهي بعد 10 دقائق، ومربوط بالمستخدم الذي بدأ الخطوة.
- يوجد تطبيق واحد نشط في السيرفر. محاولة ثانية ترد بـ `409 GITHUB_APP_EXISTS`.

لإزالة التطبيق: `POST /api/v1/instance/git-providers/github/remove`. تُغلق كل الاتصالات المبنية عليه فورًا، وتتوقف مشاريعها عن استقبال الأحداث وعن الجلب.

## ربط مؤسسة

يقوم بهذه الخطوة مالك المؤسسة أو مديرها (`git.connect`).

```http
POST /api/v1/organizations/{id}/git-connections/github/install
```

يرد داو بالعنوان `InstallUrl`، وتفتحه الواجهة في GitHub. بعد أن يختار المستخدم الحساب والمستودعات، يعيده GitHub إلى داو، فتستدعي الواجهة:

```http
POST /api/v1/organizations/{id}/git-connections/github/install-callback
```

```json
{"InstallationId": 123456, "Code": "<code-from-github>", "State": "<state-from-the-redirect>"}
```

لا يثق داو برقم التثبيت القادم من المتصفح. يستبدل الـ `Code` بتوكن المستخدم، ثم يتأكد أن التثبيت ضمن `GET /user/installations` لذلك المستخدم، ثم أن المستخدم يدير صاحب التثبيت. إذا كان الحساب شخصيًا، يجب أن يطابق رقمه رقم المستخدم في `GET /user`. وإذا كان مؤسسة، يجب أن يرد `GET /user/memberships/orgs/{org}` بالحالة `active` والدور `admin`. بعد الفحص يلغي داو التوكن في GitHub بـ `DELETE /applications/{client_id}/token` ثم يتخلص منه. لا يكفي أن يكون المستخدم متعاونًا في مستودع: لا يُقبل إلا من يدير الحساب أو المؤسسة. وإذا أنشأت التطبيق قبل إضافة `members: read`، أضفها من إعدادات التطبيق في GitHub ثم اقبلها في المؤسسة.

| الحالة | الرد |
|---|---|
| تثبيت جديد يخص المستخدم | `201` ومعه الاتصال |
| التثبيت مربوط من قبل بالمؤسسة نفسها | `200` بلا تغيير |
| التثبيت لا يخص المستخدم، أو لا يديره | `403 GITHUB_INSTALLATION_NOT_YOURS` |
| التثبيت مربوط بمؤسسة أخرى في داو | `409 GITHUB_INSTALLATION_TAKEN` |
| `State` منتهٍ أو مستعمل أو لمستخدم آخر | `400 GITHUB_SETUP_INVALID` |
| لا يوجد تطبيق في السيرفر | `409 GITHUB_APP_NOT_CONFIGURED` |

لقراءة الاتصالات: `GET /api/v1/organizations/{id}/git-connections`. ولإغلاق اتصال: `POST .../git-connections/{connectionId}/revoke`. المستودعات المربوطة به تتوقف ولا تُحذف، وحالتها `connection_revoked`.

## ربط مستودع

اعرض مستودعات الاتصال ثم اربط مشروعًا بأحدها:

```http
GET /api/v1/organizations/{id}/git-connections/{connectionId}/repositories
```

```http
PUT /api/v1/organizations/{id}/projects/{projectId}/repository
```

```json
{"ConnectionId": "<connection-id>", "ExternalId": "<repository-id>", "DefaultBranch": "main"}
```

- لا يلزم `CloneUrl` مع GitHub، ويأخذ داو العنوان من GitHub نفسه.
- يجب أن يكون المستودع ضمن قائمة مستودعات التثبيت، ولا يُقبل مستودع عام خارجه. ومن يملك `project.manage` يرى كل مستودعات التثبيت ويربط أيًّا منها، فثبّت التطبيق في GitHub على المستودعات التي يجب أن يراها داو فقط.
- للمشروع مستودع واحد. إذا كان مربوطًا بمستودع آخر، يرد داو `409 REPOSITORY_ALREADY_LINKED`، وتُعيد الطلب نفسه فيرد `200` بلا تغيير. ويمكن ربط المستودع نفسه بأكثر من مشروع في المؤسسة.
- يقرأ داو تعريف الـ pipeline من GitHub عبر الـ API عند الـ sha المطلوب، ولا يحتاج إلى clone.
- لا يُحفظ أي توكن للـ checkout. يولّد داو توكنًا جديدًا عند بدء كل تنفيذ، محصورًا في مستودع واحد وبصلاحية `contents: read` فقط، ويمرره للـ runner عبر الأسرار، وينتهي خلال ساعة.

## الأحداث ونتائج الفحص

يستقبل داو أحداث GitHub على `POST /webhooks/github`. يتحقق من التوقيع على الجسم الخام قبل أي قراءة، ويرد كما يلي:

| الحالة | الرد |
|---|---|
| توقيع صحيح وحدث جديد | `202` |
| المعرّف نفسه مرة أخرى | `200` بلا أي أثر |
| توقيع خاطئ | `401 WEBHOOK_REJECTED` |
| GitHub غير متاح للتحقق | `503` مع `Retry-After` |

- `push`: يبدأ تنفيذًا إذا كان الـ sha هو رأس الفرع في GitHub فعلًا. وإلا يُسجَّل الحدث متجاهَلًا بالسبب `superseded`.
- `pull_request`: ينفّذ طلبات المستودع نفسه. أما طلب من fork فلا يبدأ تنفيذًا بلا موافقة، ويقرأ داو مصدره من GitHub لا من الحدث. وإذا ضبطت `ForkPolicy` على `automatic`، يحصل طلب الـ fork على توكن `contents: read` للمستودع الخاص الأساسي أثناء خطوة الـ checkout. فاترك السياسة على الموافقة اليدوية للمستودعات الخاصة.
- `installation`: يحدّد داو الحالة من استعلام GitHub، فلا يؤثر إعادة إرسال حدث قديم.
- `check_run` بحالة `rerequested`: يُسجَّل متجاهَلًا بالسبب `rerun_not_supported`.

يكتب داو نتيجة كل تنفيذ في GitHub كـ check run باسم `Dhow` وبملخص قصير. لا يكتب السجلات، ولا يستعمل `statuses`.

## استكشاف الأخطاء

| الرمز | المعنى | الإصلاح |
|---|---|---|
| `GITHUB_APP_NOT_CONFIGURED` | لا يوجد GitHub App في السيرفر | ينشئه مالك السيرفر من «إعدادات السيرفر» |
| `GITHUB_APP_EXISTS` | يوجد تطبيق نشط | أزله أولًا إذا أردت استبداله |
| `GITHUB_SETUP_INVALID` | `State` أو `Code` غير صالح | ابدأ الخطوة من جديد خلال 10 دقائق من المستخدم نفسه |
| `GITHUB_INSTALLATION_NOT_YOURS` | التثبيت ليس ضمن تثبيتات المستخدم، أو المستخدم لا يدير صاحبه | سجّل الدخول في GitHub بحساب صاحب الحساب أو مدير المؤسسة التي ثبّتت التطبيق |
| `GITHUB_INSTALLATION_TAKEN` | التثبيت مربوط بمؤسسة أخرى | أغلق الاتصال في المؤسسة الأخرى أو ثبّت التطبيق على حساب آخر |
| `GITHUB_REQUEST_FAILED` | رفض GitHub الطلب أو لم يرد | راجع حالة GitHub وأعد المحاولة، وتحقق أن التطبيق غير معلّق |
| `GIT_CONNECTION_UNAVAILABLE` | الاتصال معلّق أو مغلق | أعد تفعيل التثبيت في GitHub أو اربط المؤسسة من جديد |

عند تجاوز حد الطلبات يؤجّل داو الطلب حسب `Retry-After` من GitHub، ولا يعيد المحاولة قبله.
