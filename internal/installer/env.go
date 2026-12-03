package installer

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"strings"
)

var ErrEnvEntry = errors.New("cannot be written to an env file")

type EnvEntry struct {
	Key   string
	Value string
}

func ParseEnv(data []byte) []EnvEntry {
	var out []EnvEntry
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		out = append(out, EnvEntry{Key: strings.TrimSpace(k), Value: Unquote(strings.TrimSpace(v))})
	}
	return out
}

func EnvValue(entries []EnvEntry, key string) string {
	for _, e := range entries {
		if e.Key == key {
			return e.Value
		}
	}
	return ""
}

func CheckEnv(entries ...[]EnvEntry) error {
	for _, list := range entries {
		for _, e := range list {
			if e.Key == "" || strings.TrimSpace(e.Key) != e.Key || strings.ContainsAny(e.Key, "= \t\r\n\x00") || strings.HasPrefix(e.Key, "#") || strings.ContainsAny(e.Value, "\r\n\x00") {
				return fmt.Errorf("entry %q %w", e.Key, ErrEnvEntry)
			}
		}
	}
	return nil
}

func renderValue(v string) string {
	if Unquote(strings.TrimSpace(v)) == v {
		return v
	}
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(v) + `"`
}

func RenderEnv(managed, existing []EnvEntry) []byte {
	var b bytes.Buffer
	seen := map[string]bool{}
	for _, e := range managed {
		seen[e.Key] = true
		b.WriteString(e.Key + "=" + renderValue(e.Value) + "\n")
	}
	for _, e := range existing {
		if seen[e.Key] {
			continue
		}
		seen[e.Key] = true
		b.WriteString(e.Key + "=" + renderValue(e.Value) + "\n")
	}
	return b.Bytes()
}
