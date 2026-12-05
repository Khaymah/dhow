package instancesettings

import (
	"encoding/json"
	"strconv"
	"testing"

	settingspec "github.com/Khaymah/dhow/apps/server/internal/Config/Settings"
)

func FuzzSettingCodec(f *testing.F) {
	for _, seed := range []string{`"a"`, `1`, `-9223372036854775808`, `9223372036854775808`, `1.5`, `1e3`, `true`, `"true"`, `null`, ``, `[1]`, `{"a":1}`} {
		f.Add([]byte(seed), "  42 ")
	}
	f.Add([]byte(`7`), "9223372036854775808")
	f.Add([]byte(`true`), "TRUE")
	f.Fuzz(func(t *testing.T, raw []byte, text string) {
		for _, kind := range []settingspec.Kind{settingspec.KindString, settingspec.KindInt, settingspec.KindBool, settingspec.Kind(0)} {
			key := settingspec.Key{Kind: kind}
			got, err := textOf(key, json.RawMessage(raw))
			if err == nil {
				checkText(t, key, got)
			}
			value, err := jsonOf(key, text)
			if err != nil {
				continue
			}
			if _, err := json.Marshal(value); err != nil {
				t.Fatalf("kind %d value %v does not encode: %v", kind, value, err)
			}
		}
	})
}

func checkText(t *testing.T, key settingspec.Key, got string) {
	t.Helper()
	switch key.Kind {
	case settingspec.KindInt:
		if _, err := strconv.ParseInt(got, 10, 64); err != nil {
			t.Fatalf("int setting text %q is not an int64", got)
		}
	case settingspec.KindBool:
		if got != "true" && got != "false" {
			t.Fatalf("bool setting text %q", got)
		}
	case settingspec.KindString:
	default:
		t.Fatalf("kind %d produced text %q", key.Kind, got)
	}
}
