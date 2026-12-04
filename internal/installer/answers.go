package installer

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"
	"unicode"

	"go.yaml.in/yaml/v3"
)

const MaxAnswersBytes = 64 << 10

var ErrInvalidAnswers = errors.New("invalid answers")

func DecodeAnswers(r io.Reader, into any) error {
	data, err := io.ReadAll(io.LimitReader(r, MaxAnswersBytes+1))
	if err != nil {
		return fmt.Errorf("read answers: %w", err)
	}
	if len(data) > MaxAnswersBytes {
		return fmt.Errorf("%w: the file is larger than %d bytes", ErrInvalidAnswers, MaxAnswersBytes)
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(into); err != nil {
		if errors.Is(err, io.EOF) {
			return fmt.Errorf("%w: the file is empty", ErrInvalidAnswers)
		}
		return fmt.Errorf("%w: %w", ErrInvalidAnswers, err)
	}
	if err := refuseControlCharacters(reflect.ValueOf(into)); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidAnswers, err)
	}
	var extra yaml.Node
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return fmt.Errorf("%w: only one YAML document is allowed", ErrInvalidAnswers)
	}
	return nil
}

var errControlCharacter = errors.New("a value holds a control character such as a tab or a line break")

func refuseControlCharacters(v reflect.Value) error {
	switch v.Kind() {
	case reflect.String:
		if strings.ContainsFunc(v.String(), isControl) {
			return errControlCharacter
		}
	case reflect.Pointer, reflect.Interface:
		if !v.IsNil() {
			return refuseControlCharacters(v.Elem())
		}
	case reflect.Struct:
		for i := range v.NumField() {
			if err := refuseControlCharacters(v.Field(i)); err != nil {
				return err
			}
		}
	case reflect.Slice, reflect.Array:
		for i := range v.Len() {
			if err := refuseControlCharacters(v.Index(i)); err != nil {
				return err
			}
		}
	case reflect.Map:
		for it := v.MapRange(); it.Next(); {
			if err := refuseControlCharacters(it.Key()); err != nil {
				return err
			}
			if err := refuseControlCharacters(it.Value()); err != nil {
				return err
			}
		}
	}
	return nil
}

func isControl(r rune) bool {
	return unicode.IsControl(r) || r == ' ' || r == ' '
}

func EncodeAnswers(header string, v any) ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteString(header)
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(v); err != nil {
		return nil, fmt.Errorf("encode answers: %w", err)
	}
	if err := enc.Close(); err != nil {
		return nil, fmt.Errorf("encode answers: %w", err)
	}
	return buf.Bytes(), nil
}
