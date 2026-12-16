# ADR-0147: حد I/O للـ sandbox ومنع `socketcall` (بيقفل R12-4)

- **الحالة:** مقبول.
- **التاريخ:** 2026-12-14
- **بيكمّل:** [ADR-0043](0043-job-sandbox-rootless-podman.md) و[ADR-0056](0056-sandbox-hardening-after-the-m3-6-review.md) (كان سايب الاتنين مفتوحين).
- **مش بيغيّر:** [ADR-0067](0067-selinux-enforcing-not-supported-yet.md) و[ADR-0068](0068-first-production-release-scope.md): SELinux فاضل مؤجّل.

## السياق
بند R12-4 في `docs/security-model.md` (§16.3) كان فيه تلات حاجات: الـ sandbox من غير حد I/O، و`socketcall` على 32-bit مسموح، وcgroup v1 وSELinux مش مدعومين. الأخيرين اتقرّروا قبل كده. الأولين كانوا بند مفتوح في `Plan/Status.md` من غير قرار مكتوب.

- من غير حد I/O، job واحد ممكن يكتب أو يقرا من القرص بأقصى سرعة ويبطّئ كل الـ jobs التانية والـ runner نفسه. الذاكرة والـ CPU والـ pids ليهم حدود، والقرص لأ.
- `socketcall` هو الـ syscall اللي بيدخل منه الـ 32-bit على كل عمليات الـ socket، وعائلة العنوان بتتبعت جواه في ذاكرة الـ process مش في argument. فقاعدة `socket` في الـ seccomp (unix وinet وinet6 وnetlink بس) مابتشوفهاش، وبالتالي الـ 32-bit يقدر يفتح أي عائلة socket ويتخطّى القاعدة. (النواة الجديدة بتدّي syscalls مباشرة لـ socket على x86 32-bit، فالـ binaries الحديثة مش محتاجاها.)

## القرار
### 1. حد I/O
1. **الأداة:** `io.max` في cgroup v2، عن طريق `--device-read-bps` و`--device-write-bps` و`--device-read-iops` و`--device-write-iops` في `podman create`. نفس الحد للقراءة والكتابة. الـ controller `io` كان أصلًا في `RequiredControllers`، فمفيش فحص تفويض جديد.
2. **الإعداد على مستوى الـ runner مش الـ job** (زي `DHOW_RUNNER_IMAGE_STORE_MAX`)، لأن الحد بيحمي الجهاز، ومحدش من الـ pipeline محتاج يغيّره. فمفيش تغيير في الـ proto ولا الـ jobspec ولا السيرفر.
   - `DHOW_RUNNER_IO_BPS`: الافتراضي `256MiB` في الثانية، من `1MiB` لـ `16GiB`.
   - `DHOW_RUNNER_IO_IOPS`: الافتراضي `4000` عملية في الثانية، من 100 لـ 1000000.
   - `DHOW_RUNNER_IO_DEVICE`: اختياري، مسار جهاز كتل تحت `/dev/` من غير `:`.
   - أي قيمة غلط بتوقّف الـ runner وقت الإقلاع باسم المتغيّر (fail closed، زي باقي الحدود).
3. **القرص اللي بيتحدّ عليه:** اللي عليه `DHOW_RUNNER_STATE_DIR`، لأن طبقات الصور (overlay) وملفات التحكم والـ inputs كلها هناك. مساحة `/workspace` و`/tmp` في الذاكرة (tmpfs) فمالهمش I/O على القرص. الحل بيمشي كده: `stat` على المجلد يدّي `st_dev`، ومنه `/sys/dev/block/MAJ:MIN`. لو ده partition بنطلع للقرص الكامل (النواة بترفض `io.max` على partition)، ولو LVM أو dm بنفضل عليه. وبنعدّي `/dev/block/MAJ:MIN` على symlinks للوصول لاسم الجهاز اللي Podman بيقبله.
4. **لو القرص مالقيناهوش (قرار مقصود):**
   - **fail closed:** الـ runner مابيبدأش (`ErrIODevice`) والرسالة بتقول يكتب `DHOW_RUNNER_IO_DEVICE`. ده بيحصل مثلًا على btrfs (الـ device رقمه وهمي) أو NFS. أنا اخترته لأن حد سايب بصمت أسوأ من runner واقف برسالة واضحة، والتنصيب الافتراضي (ext4 أو xfs على قرص أو LVM) بيتحل لوحده.
   - **الاستثناء الوحيد:** مجلد الحالة على tmpfs أو ramfs. ساعتها مفيش قرص أصلًا، فالحد مالوش معنى، والـ runner بيكمّل وبيكتب تحذير. (ده اللي بيخلّي اختبارات الـ isolation اللي بتشتغل في `/tmp` تفضل شغّالة.)
5. **التحقق بعد الإنشاء:** `verifyCgroup` بيقرا `io.max` من الـ cgroup ويطابق `rbps` و`wbps` و`riops` و`wiops` للجهاز. أي اختلاف أو سطر ناقص أو ملف مش موجود بيرجّع `ErrPolicyMismatch` والـ job بيفشل (زي pids وmemory)، فمفيش job بيشتغل من غير حد مطبَّق.

### 2. `socketcall`
اتشال من قاعدة الـ allow واتحط في قاعدة الـ EPERM (`BlockedSyscalls`)، جنب `ptrace` و`bpf`. اتعمل اختبار إن مفيش قاعدة allow تفتحه تاني. الـ `ipc` (SysV mux) مش جزء من القرار ده: مش شبكة، والـ IPC namespace private.

## النتيجة
- **المستخدم:** job بيقرا أو بيكتب أكتر من 256 MiB/s أو 4000 عملية في الثانية على القرص بيتبطّأ بدل ما يخنق الباقي. القيم الافتراضية واسعة على NVMe وقرص عادي، ومن عنده قرص أسرع أو أبطأ يعدّلها.
- **تغيير سلوك:** binary بـ 32-bit قديم بيستخدم `socketcall` بس مش هيقدر يفتح sockets (بيرجع EPERM). ADR-0056 كان سايبه عشان كده، وقرّرنا إن قفل الـ bypass أهم، لأن الـ runner بيشغّل كود مش موثوق.
- **جهاز على btrfs أو NFS** لازم يضبط `DHOW_RUNNER_IO_DEVICE` قبل ما الـ runner يشتغل.
- **الاختبارات:** `TestVerifyCgroupIOMax` و`TestIOLimitFollowsAPartitionToItsWholeDisk` و`TestResolveIOFailsClosedForAnUnknownDeviceAndSkipsOnlyMemory` و`TestIOArgs` (`Podman.IO_test.go`، `Podman.Cgroup_test.go`)، و`TestIODefaults` و`TestIOSettings` (`Config/IO_test.go`)، و`TestSocketcallIsDeniedAndNoRuleAllowsIt` (`Podman.Seccomp_test.go`).
- **اختبار الـ isolation الحقيقي** لإن `io.max` بيتطبّق فعلًا (بـ Podman حقيقي) ماتكتبش في الـ commit ده، لأنه محتاج Podman وcgroup v2 مفوَّض. الـ unit tests بتغطي الحل والـ args والتحقق من الملف.

## البدائل اللي اترفضت
- **حد I/O لكل job من الـ pipeline:** محتاج تغيير في الـ proto والـ jobspec والسيرفر والواجهة علشان قيمة بتحمي الجهاز مش المستخدم. ممكن يرجع لو ظهر طلب فعلي.
- **نتخطّى الحد بصمت لما القرص مايتلقاش:** بيخلّي الحماية تختفي من غير ما حد يعرف. اترفض.
- **متغيّر `off` يقفل الحد:** نفس المشكلة، وكمان بيتحوّل لإعداد افتراضي عند الناس. مفيش. وقيم الحد الأقصى (`16GiB` و`1000000`) عالية كفاية لو حد عايز تقريبًا من غير حد.
- **`io.weight` بدل `io.max`:** بيوزّع بس لما فيه تنافس ومابيحطّش سقف.
- **قاعدة seccomp بتفلتر `socketcall` بنوع الـ call:** مش ممكنة، لأن الـ seccomp مابيشوفش الذاكرة اللي فيها الـ args.

## تعديل بعد أول تشغيل isolation (2026-12-14)
أول `ci` على الـ branch وقّع كل اختبارات الـ isolation بـ `crun: seccomp_rule_add_array: File exists`. السبب إن libseccomp على x86 بـ 32-bit بيبني قواعد `socketcall` لوحده من قواعد `socket` اللي فيها فلتر نوع العنوان، فلما الملف يسمّي `socketcall` في قاعدة تانية القاعدتين بيتعارضوا وcrun بيرفض الملف كله.

القرار: `socketcall` اتشال من الملف ومن `BlockedSyscalls`، و`SCMP_ARCH_X86` اتشال من الـ sub-architectures بتاعة x86_64 (فضل `SCMP_ARCH_X32` لأنه بيستخدم `socket` المباشر). يعني أي syscall من x86 بـ 32-bit جوه الـ sandbox مرفوض من الـ kernel، فمفيش طريق للشبكة من غير فلتر نوع العنوان. على arm64 الـ 32-bit (ARM EABI) مفيهوش `socketcall` أصلًا، والـ runner بيدعم amd64 وarm64 بس.

- **تغيير سلوك أوسع من الأول:** أي برنامج x86 بـ 32-bit مش هيشتغل جوه الـ sandbox خالص، مش بس الـ sockets.
- **الاختبار:** `TestThirtyTwoBitX86IsOutOfTheProfileSoSocketcallCannotBypassTheSocketFilter` بدل `TestSocketcallIsDeniedAndNoRuleAllowsIt`، وبيتأكد إن مفيش قاعدة بتسمّي `socketcall` وإن x86 بـ 32-bit مش في الملف.

## تعديل بعد ليالي demo (2026-12-16)
ليلتين `demo` على `c699103` وقعوا كلهم: الـ runner جوه `deploy/dev/compose.yaml` كان بيرفض يبدأ ويقول `no device node for 252:0: lstat /dev/block`. السبب إن الـ container ده `privileged` فجهاز القرص نفسه موجود في `/dev`، لكن `/dev/block/MAJ:MIN` symlinks بيعملها udev على الـ host ومش موجودة جوه أي container. يعني أي runner بيشتغل جوه container كان هيقع بنفس الطريقة.

القرار: لو `/dev/block/MAJ:MIN` مش موجود، الـ runner بياخد اسم الجهاز من `DEVNAME` في `/sys/dev/block/MAJ:MIN/uevent` (اسم النواة نفسها للجهاز ده)، وبيدوّر عليه تحت `/dev`. الاسم لازم يبقى مسار محلي (مفيش `..` ولا مسار مطلق)، والجهاز لازم يبقى موجود. لو أي حاجة من دول فشلت بيفضل fail closed بنفس `ErrIODevice`.

- **الاختبار:** `TestIOLimitFollowsAPartitionToItsWholeDisk` بقى فيه قرص من غير `/dev/block`، واسم بيحاول يطلع بره `/dev`، واسم مالوش جهاز.
