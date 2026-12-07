package main

import (
	"errors"
	"fmt"
	"io"

	i18n "github.com/Khaymah/dhow/apps/server/internal/Core/I18n"
	installer "github.com/Khaymah/dhow/apps/server/internal/Core/Installer"
)

const docsBaseURL = "https://github.com/Khaymah/dhow/blob/main/docs/"

var fixLabels = map[i18n.Locale][2]string{
	i18n.En: {"What to do", "More"},
	i18n.Ar: {"ماذا تفعل", "للمزيد"},
}

type namedError interface{ Name() string }

func fixLocale(locale string) i18n.Locale {
	if installer.ChooseLang("", "", locale) == installer.LangAr {
		return i18n.Ar
	}
	return i18n.En
}

func printFix(w io.Writer, err error, locale string) {
	var named namedError
	if !errors.As(err, &named) {
		return
	}
	l := fixLocale(locale)
	fix := i18n.Fix(l, named.Name())
	if fix == "" {
		return
	}
	labels := fixLabels[l]
	_, _ = fmt.Fprintf(w, "%s: %s\n", labels[0], fix)
	path := i18n.DocsPath(l, named.Name())
	if path == "" {
		return
	}
	root := docsBaseURL
	if l == i18n.En {
		root += "en/"
	}
	_, _ = fmt.Fprintf(w, "%s: %s%s\n", labels[1], root, path)
}
