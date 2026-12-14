package helprefs

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/Khaymah/dhow/internal/safefile"
)

const (
	BinaryCLI    = "dhow"
	BinaryServer = "dhow-server"

	maxContentBytes = 8 << 20
)

var (
	envName  = regexp.MustCompile(`DHOW_[A-Z0-9_]*[A-Z0-9]`)
	codeText = regexp.MustCompile(`"Type": "code",\s*"Text": ("(?:[^"\\]|\\.)*")`)
	word     = regexp.MustCompile(`^[a-z][a-z-]*$`)
	prompts  = []string{"$", "sudo"}
)

type Command struct {
	Binary string
	Words  []string
}

type Tree map[string][]string

func Read(path string) (string, error) {
	raw, err := safefile.ReadRegular(path, maxContentBytes)
	if err != nil {
		return "", fmt.Errorf("read the generated help content: %w", err)
	}
	return string(raw), nil
}

func EnvNames(content string) []string {
	found := envName.FindAllString(content, -1)
	slices.Sort(found)
	return slices.Compact(found)
}

func Commands(content string) ([]Command, error) {
	var out []Command
	for _, m := range codeText.FindAllStringSubmatch(content, -1) {
		var text string
		if err := json.Unmarshal([]byte(m[1]), &text); err != nil {
			return nil, fmt.Errorf("decode a code sample of the help content: %w", err)
		}
		for line := range strings.SplitSeq(text, "\n") {
			out = append(out, commandsOf(strings.Fields(line))...)
		}
	}
	return out, nil
}

func commandsOf(tokens []string) []Command {
	for len(tokens) > 0 && slices.Contains(prompts, tokens[0]) {
		tokens = tokens[1:]
	}
	var out []Command
	for i, tok := range tokens {
		if tok == BinaryServer || (tok == BinaryCLI && i == 0) {
			out = append(out, Command{Binary: tok, Words: wordsAfter(tokens[i+1:])})
		}
	}
	return out
}

func wordsAfter(tokens []string) []string {
	var words []string
	for _, tok := range tokens {
		if !word.MatchString(tok) {
			break
		}
		words = append(words, tok)
	}
	return words
}

func Unknown(commands []Command, trees map[string]Tree) []string {
	var bad []string
	for _, c := range commands {
		tree, owned := trees[c.Binary]
		if !owned {
			continue
		}
		if name, ok := unknownName(c, tree); !ok {
			bad = append(bad, name)
		}
	}
	slices.Sort(bad)
	return slices.Compact(bad)
}

func unknownName(c Command, tree Tree) (string, bool) {
	if len(c.Words) == 0 {
		return "", true
	}
	subs, known := tree[c.Words[0]]
	if !known {
		return c.Binary + " " + c.Words[0], false
	}
	if len(subs) > 0 && len(c.Words) > 1 && !slices.Contains(subs, c.Words[1]) {
		return c.Binary + " " + c.Words[0] + " " + c.Words[1], false
	}
	return "", true
}

func UnknownEnv(content string, declared []string) []string {
	var bad []string
	for _, name := range EnvNames(content) {
		if !slices.Contains(declared, name) {
			bad = append(bad, name)
		}
	}
	return bad
}
