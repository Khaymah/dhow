package i18n

const pageAboutDoctor = "guides/about-and-doctor.md"

var (
	refDoctorBackup = docsRef{pageBackup, "نسخة-يومية", "a-daily-backup"}
	refDoctorHost   = docsRef{pageAboutDoctor, "فحوصات-الجهاز-التي-يكتبها-المساعد", "host-checks-the-update-helper-writes"}
)

var doctorDocs = map[string]docsRef{
	"backupAge":       refDoctorBackup,
	"updateUnits":     refDoctorHost,
	"updateHelper":    refDoctorHost,
	"updateAttention": refUpdateButton,
	"unit":            refDoctorHost,
	"permissions":     refDoctorHost,
}

func DoctorDocsPath(locale Locale, code string) string {
	ref, ok := doctorDocs[code]
	if !ok {
		return ""
	}
	return pathOf(locale, ref)
}

func DoctorDocsCodes() []string {
	out := make([]string, 0, len(doctorDocs))
	for code := range doctorDocs {
		out = append(out, code)
	}
	return out
}

func pathOf(locale Locale, ref docsRef) string {
	anchor := ref.ArAnchor
	if locale == En {
		anchor = ref.EnAnchor
	}
	if anchor == "" {
		return ref.Page
	}
	return ref.Page + "#" + anchor
}
