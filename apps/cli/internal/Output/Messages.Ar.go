package output

var arMessages = map[Key]string{
	KeyUsage: `الاستخدام:
  dhow lint [--format text|json] [--lang en|ar] [path]
  dhow migrate [--check] [--write] [--lang en|ar] [path]
  dhow version
  dhow help

يفحص dhow lint ملف .dhow.yml بقواعد سيرفر داو نفسها، دون اتصال بالشبكة.
المسار الافتراضي هو .dhow.yml في المجلد الحالي. وإذا كان المسار مجلدًا، فيفحص dhow lint ملف .dhow.yml الذي فيه.

يقول dhow migrate هل يحتاج ملف .dhow.yml إلى الانتقال إلى نسخة أحدث، دون اتصال بالشبكة. لا توجد اليوم إلا النسخة 1، فلا يحتاج أي ملف إلى ذلك.
الخيار --check يكتفي بالتقرير. والخيار --write يعيد كتابة الملف حين توجد نسخة أحدث.

أكواد الخروج:
  0  الملف صحيح (وقد تكون فيه تحذيرات)
  1  في الملف أخطاء، والسيرفر يرفضه
  2  لا يمكن قراءة الملف، أو الأمر غير صحيح
  ويخرج dhow migrate --check بالرقم 1 أيضًا حين يحتاج الملف إلى انتقال
`,
	KeyHint:           "شغّل dhow help لترى الأوامر.",
	KeyUnknownCommand: "dhow: %s ليس أمرًا.",
	KeyUnknownOption:  "dhow lint: %s ليس خيارًا.",
	KeyOptionValue:    "dhow lint: يحتاج %s إلى قيمة.",
	KeyFormatInvalid:  "dhow lint: قيمة --format هي text أو json.",
	KeyLangInvalid:    "dhow lint: قيمة --lang هي en أو ar.",
	KeyTooManyPaths:   "dhow lint: اكتب مسارًا واحدًا فقط.",
	KeyFileNotFound:   "dhow lint: %s: الملف غير موجود.",
	KeyFileNotRegular: "dhow lint: %s: هذا ليس ملفًا عاديًا.",
	KeyFileSymlink:    "dhow lint: %s: هذا رابط رمزي (symlink). لا يتبع dhow lint الروابط، حتى لا يستطيع أي pull request أن يوجّهه إلى ملف آخر على هذا الجهاز. افحص الملف الأصلي نفسه.",
	KeyFileNoAccess:   "dhow lint: %s: ليست لديك صلاحية قراءة هذا الملف.",
	KeyFileUnreadable: "dhow lint: %s: لا يمكن قراءة الملف.",
	KeyValid:          "%s: خطوات النشر صحيحة.",
	KeyValidWarnings:  "%s: خطوات النشر صحيحة، وفيها تحذيرات عددها %d.",
	KeyInvalid:        "%s: الأخطاء %d، والتحذيرات %d. يرفض السيرفر خطوات النشر هذه.",
	KeySeverityError:  "خطأ",
	KeySeverityWarn:   "تحذير",
	KeyAt:             "في",

	KeyMigrateCurrent:     "%s: نسخة الملف %d هي الحالية. لا حاجة إلى انتقال.",
	KeyMigrateNeeded:      "%s: نسخة الملف %d تعمل الآن لكنها ستتوقف في إصدار قادم. شغّل dhow migrate --write.",
	KeyMigrateUnsupported: "%s: نسخة الملف %d غير مدعومة في هذا الإصدار من dhow. حدّث dhow، أو حدّث السيرفر إن كان الملف أحدث.",
	KeyMigrateInvalid:     "%s: الملف ليس .dhow.yml صحيحًا. شغّل dhow lint لترى السبب.",
	KeyMigrateNoWrite:     "%s: لا توجد نسخة أحدث من النسخة %d ينتقل إليها الملف بعد، فلم نكتب شيئًا.",
	KeyMigrateUnknownOpt:  "dhow migrate: %s ليس خيارًا.",
	KeyMigrateOptionValue: "dhow migrate: يحتاج %s إلى قيمة.",
	KeyMigrateTooMany:     "dhow migrate: اكتب مسارًا واحدًا فقط.",
}
