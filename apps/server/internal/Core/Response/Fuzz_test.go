package response_test

import (
	"strings"
	"testing"

	response "github.com/Khaymah/dhow/apps/server/internal/Core/Response"
)

func FuzzETagMatches(f *testing.F) {
	tag, err := response.ETagOf(map[string]string{"Name": "داو"})
	if err != nil {
		f.Fatal(err)
	}
	for _, h := range []string{
		tag,
		"W/" + tag,
		"*",
		`"a", ` + tag,
		tag + ",",
		`"a",,` + tag,
		"W/",
		"",
		" " + tag + " ",
		strings.Repeat(",", 1000) + tag,
		`"x"` + tag,
	} {
		f.Add(h, true, tag)
	}
	f.Add("*", true, "")
	f.Add(`"a"`, false, `"a"`)
	f.Fuzz(func(t *testing.T, header string, present bool, etag string) {
		var h *string
		if present {
			h = &header
		}
		got := response.ETagMatches(h, etag)
		if !present && got {
			t.Fatal("a missing header matched")
		}
		if etag == "" && got {
			t.Fatal("an empty tag matched")
		}
		if !got || !strings.HasPrefix(etag, `"`) {
			return
		}
		ok := false
		for _, part := range strings.Split(header, ",") {
			part = strings.TrimSpace(part)
			if part == "*" || part == etag || part == "W/"+etag {
				ok = true
			}
		}
		if !ok {
			t.Fatalf("%q matched %q without a part that equals it", header, etag)
		}
	})
}

func FuzzETagOf(f *testing.F) {
	for _, s := range []string{"", "a", "داو", "\x00\xff", strings.Repeat("x", 1<<12)} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, v string) {
		tag, err := response.ETagOf(map[string]string{"V": v})
		if err != nil {
			return
		}
		again, _ := response.ETagOf(map[string]string{"V": v})
		if tag != again {
			t.Fatal("the same value has two tags")
		}
		if len(tag) < 3 || tag[0] != '"' || tag[len(tag)-1] != '"' || strings.ContainsAny(tag[1:len(tag)-1], `", *`) {
			t.Fatalf("a tag that is not one quoted token: %q", tag)
		}
		if !response.ETagMatches(&tag, tag) {
			t.Fatal("a tag does not match itself")
		}
	})
}
