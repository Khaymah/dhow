package resolved_test

import (
	"bytes"
	"encoding/json"
	"path"
	"strings"
	"testing"

	"github.com/Khaymah/dhow/apps/plugins/deploy-compose/internal/resolved"
)

func FuzzResolvedCheck(f *testing.F) {
	f.Add(model(nil), false)
	f.Add(append([]byte("WARN[0000] a warning\n"), model(nil)...), false)
	f.Add(append(model(nil), []byte("\n{}")...), false)
	f.Add(model(func(m, web map[string]any) { web["privileged"] = true }), false)
	f.Add(model(func(m, web map[string]any) { web["privileged"] = true }), true)
	f.Add(model(func(m, web map[string]any) { web["build"] = map[string]any{"context": "."} }), false)
	f.Add(model(func(m, web map[string]any) { web["image"] = "evil" }), false)
	f.Add(model(func(m, web map[string]any) { web["network_mode"] = "host" }), false)
	f.Add(model(func(m, web map[string]any) {
		web["volumes"] = []any{map[string]any{"type": "bind", "source": release + "/../../etc", "target": "/x", "read_only": true}}
	}), false)
	f.Add(model(func(m, web map[string]any) {
		web["volumes"] = []any{map[string]any{"type": "bind", "source": release + "/conf", "target": "/x"}}
	}), false)
	f.Add(model(func(m, web map[string]any) { m["name"] = "other" }), false)
	f.Add(model(func(m, web map[string]any) { m["services"] = map[string]any{} }), false)
	f.Add(model(func(m, web map[string]any) { m["volumes"] = map[string]any{"v": map[string]any{"driver": "nfs"}} }), false)
	f.Add([]byte(`{"name":"shop","services":null}`), false)
	f.Add([]byte(`{`), false)
	f.Add([]byte(``), true)
	f.Add([]byte("\n{\"name\":\"shop\"}"), false)
	f.Add([]byte(`{"name":"مشروع","services":{"web":{"image":"x"}}}`), false)
	f.Fuzz(func(t *testing.T, out []byte, allowUnsafe bool) {
		e := expect()
		e.AllowUnsafe = allowUnsafe
		if err := resolved.Check(out, e); err != nil {
			return
		}
		start := bytes.Index(out, []byte("\n{")) + 1
		if bytes.HasPrefix(out, []byte("{")) {
			start = 0
		}
		var doc map[string]any
		if (start == 0 && !bytes.HasPrefix(out, []byte("{"))) || json.NewDecoder(bytes.NewReader(out[start:])).Decode(&doc) != nil {
			t.Fatal("a model that cannot be read was accepted")
		}
		if name, _ := doc["name"].(string); name != e.Project {
			t.Fatalf("a model of another project was accepted: %q", name)
		}
		services, _ := doc["services"].(map[string]any)
		if len(services) != 1 {
			t.Fatalf("a model with services that were not checked was accepted: %d", len(services))
		}
		web, _ := services["web"].(map[string]any)
		if web["image"] != image {
			t.Fatalf("an image that is not the pinned one was accepted: %v", web["image"])
		}
		if _, ok := web["build"]; ok {
			t.Fatal("a service that builds an image was accepted")
		}
		volumes, _ := web["volumes"].([]any)
		for _, v := range volumes {
			mount, _ := v.(map[string]any)
			if mount["type"] == "bind" && !allowUnsafe {
				source, _ := mount["source"].(string)
				if !strings.HasPrefix(path.Clean(source), release+"/") || mount["read_only"] != true {
					t.Fatalf("a bind outside the release or a writable bind was accepted: %v", mount)
				}
			}
		}
		if !allowUnsafe {
			for _, key := range []string{"privileged", "cap_add", "devices", "volumes_from", "use_api_socket"} {
				if v, ok := web[key]; ok && v != nil && v != false && v != "" {
					if list, isList := v.([]any); !isList || len(list) > 0 {
						t.Fatalf("a service with %s was accepted: %v", key, v)
					}
				}
			}
			if mode, _ := web["network_mode"].(string); mode != "" && mode != "none" {
				t.Fatalf("a network mode was accepted: %q", mode)
			}
		}
	})
}
