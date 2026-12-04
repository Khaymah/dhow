package main

type navGroup struct {
	Ar    string
	En    string
	Pages []string
}

const releasesPrefix = "releases/"

var navGroups = []navGroup{
	{Ar: "ابدأ من هنا", En: "Get started", Pages: []string{
		"requirements.md", "install.md", "install/README.md", "install/compose.md", "install/installer.md",
		"install/binary-systemd.md", "install/local.md",
	}},
	{Ar: "التشغيل والصيانة", En: "Operate", Pages: []string{
		"install/configuration.md", "install/reverse-proxy.md", "install/keys.md", "install/backup.md",
		"install/upgrades.md", "install/updates.md", "install/troubleshooting.md",
	}},
	{Ar: "أدلة الاستخدام", En: "Guides", Pages: []string{
		"guides/home.md", "guides/projects.md", "guides/jobs.md", "guides/environments.md", "guides/secrets.md",
		"guides/git.md", "guides/github.md", "guides/deploy-ssh.md", "guides/deploy-compose.md", "guides/ingest.md",
		"guides/ingest-action.md", "guides/oidc.md", "guides/organization.md", "guides/notifications.md",
		"guides/instance-settings.md", "guides/about-and-doctor.md", "guides/help-and-faq.md",
		"guides/accessibility.md",
	}},
	{Ar: "أجهزة التشغيل", En: "Runners", Pages: []string{
		"runner/README.md", "runner/install.md", "runner/register.md", "runner/run.md", "runner/configuration.md",
		"runner/keys.md", "runner/doctor.md", "runner/chaos.md",
	}},
	{Ar: "المراجع", En: "Reference", Pages: []string{
		"cli.md", "pipeline-spec.md", "architecture.md", "ui-principles.md", "development.md", "faq.md", "community.md",
		"editions-and-licensing.md", "roadmap.md",
	}},
	{Ar: "الأمان", En: "Security", Pages: []string{
		"security-model.md", "security/advisories.md", "security/release-keys.md", "security/auth-review-checklist.md",
		"security/kernel-advisories.md", "security/pentest-scope.md",
	}},
	{Ar: "الإصدارات", En: "Releases", Pages: []string{releasesPrefix}},
}

type langLabels struct {
	Lang        string
	Dir         string
	SiteName    string
	HomeIntro   string
	NavLabel    string
	SkipLabel   string
	HomeLabel   string
	SwitchLabel string
	SourceLabel string
}

var labelsByLang = map[string]langLabels{
	"ar": {
		Lang: "ar", Dir: "rtl", SiteName: "وثائق داو",
		HomeIntro:   "داو منصة نشر مستمر آمنة تثبّتها عندك. اختر قسمًا من القائمة لتبدأ.",
		NavLabel:    "التنقل في الوثائق",
		SkipLabel:   "انتقل إلى المحتوى",
		HomeLabel:   "الرئيسية",
		SwitchLabel: "English",
		SourceLabel: "المصدر على GitHub",
	},
	"en": {
		Lang: "en", Dir: "ltr", SiteName: "Dhow documentation",
		HomeIntro:   "Dhow is a secure continuous deployment platform you install yourself. Pick a section to start.",
		NavLabel:    "Documentation navigation",
		SkipLabel:   "Skip to content",
		HomeLabel:   "Home",
		SwitchLabel: "العربية",
		SourceLabel: "Source on GitHub",
	},
}
