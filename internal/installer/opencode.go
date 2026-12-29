package installer

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

type jsoncMember struct {
	key      string
	keyStart int
	value    *jsoncValue
}

type jsoncValue struct {
	kind          byte
	start         int
	end           int
	objectMembers []jsoncMember
	arrayValues   []*jsoncValue
	scalar        any
	trailingComma bool
}

type jsoncParser struct {
	data []byte
	pos  int
}

func mergeOpenCodeConfig(path, binary string) (bool, error) {
	data, err := os.ReadFile(path)
	mode := fs.FileMode(0o600)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return false, fmt.Errorf("read OpenCode config: %w", err)
	}
	if err == nil {
		if info, statErr := os.Stat(path); statErr == nil {
			mode = info.Mode().Perm()
		}
	}
	if len(bytes.TrimSpace(data)) == 0 {
		data = []byte("{}")
	}

	var changed bool
	for _, key := range []string{"mcp", "servers", serverName} {
		parentPath := []string{}
		if key == "servers" {
			parentPath = []string{"mcp"}
		} else if key == serverName {
			parentPath = []string{"mcp", "servers"}
		}
		root, err := parseJSONC(data)
		if err != nil {
			return false, fmt.Errorf("parse OpenCode config %s: %w", path, err)
		}
		parent, err := jsoncObjectAtPath(root, parentPath)
		if err != nil {
			return false, fmt.Errorf("merge OpenCode config %s: %w", path, err)
		}
		member, exists, err := parent.findMember(key)
		if err != nil {
			return false, fmt.Errorf("merge OpenCode config %s: %w", path, err)
		}
		if !exists {
			next, didChange, err := setJSONCMember(data, parent, key, map[string]any{}, false)
			if err != nil {
				return false, fmt.Errorf("merge OpenCode config %s: %w", path, err)
			}
			data = next
			changed = changed || didChange
			continue
		}
		if member.value.kind != '{' {
			return false, fmt.Errorf("OpenCode config %s has a non-object %s entry; left unchanged", path, key)
		}
	}

	command := []any{binary, "mcp"}
	if next, didChange, err := upsertJSONCPath(data, []string{"mcp", "servers", serverName}, "type", "local"); err != nil {
		return false, fmt.Errorf("merge OpenCode config %s: %w", path, err)
	} else {
		data, changed = next, changed || didChange
	}
	if next, didChange, err := upsertJSONCPath(data, []string{"mcp", "servers", serverName}, "command", command); err != nil {
		return false, fmt.Errorf("merge OpenCode config %s: %w", path, err)
	} else {
		data, changed = next, changed || didChange
	}
	if !changed {
		return false, nil
	}
	return writeIfChangedWithMode(path, data, mode)
}

func upsertJSONCPath(data []byte, objectPath []string, key string, value any) ([]byte, bool, error) {
	root, err := parseJSONC(data)
	if err != nil {
		return nil, false, err
	}
	object, err := jsoncObjectAtPath(root, objectPath)
	if err != nil {
		return nil, false, err
	}
	return setJSONCMember(data, object, key, value, true)
}

func setJSONCMember(data []byte, object *jsoncValue, key string, value any, replace bool) ([]byte, bool, error) {
	member, exists, err := object.findMember(key)
	if err != nil {
		return nil, false, err
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, false, fmt.Errorf("encode OpenCode config value: %w", err)
	}
	if exists {
		current := member.value.toAny()
		if sameJSON(current, value) {
			return data, false, nil
		}
		if !replace && member.value.kind == '{' {
			return data, false, nil
		}
		updated := make([]byte, 0, len(data)-member.value.end+member.value.start+len(encoded))
		updated = append(updated, data[:member.value.start]...)
		updated = append(updated, encoded...)
		updated = append(updated, data[member.value.end:]...)
		return updated, true, nil
	}
	indent := jsoncChildIndent(data, object)
	closingIndent := jsoncIndentAt(data, object.start)
	separator := ""
	if len(object.objectMembers) > 0 && !object.trailingComma {
		separator = ","
	}
	property := separator + "\n" + indent + string(mustJSON(key)) + ": " + string(encoded) + "\n" + closingIndent
	updated := make([]byte, 0, len(data)+len(property))
	updated = append(updated, data[:object.end-1]...)
	updated = append(updated, property...)
	updated = append(updated, data[object.end-1:]...)
	return updated, true, nil
}

func jsoncObjectAtPath(root *jsoncValue, path []string) (*jsoncValue, error) {
	current := root
	for _, key := range path {
		member, ok, err := current.findMember(key)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, fmt.Errorf("missing OpenCode config object %q", key)
		}
		if member.value.kind != '{' {
			return nil, fmt.Errorf("OpenCode config value %q is not an object", key)
		}
		current = member.value
	}
	return current, nil
}

func (value *jsoncValue) findMember(key string) (jsoncMember, bool, error) {
	if value == nil || value.kind != '{' {
		return jsoncMember{}, false, errors.New("OpenCode config value is not an object")
	}
	var found jsoncMember
	count := 0
	for _, member := range value.objectMembers {
		if member.key == key {
			found = member
			count++
		}
	}
	if count > 1 {
		return jsoncMember{}, false, fmt.Errorf("OpenCode config has duplicate %q keys; left unchanged", key)
	}
	return found, count == 1, nil
}

func (value *jsoncValue) toAny() any {
	switch value.kind {
	case '{':
		result := make(map[string]any, len(value.objectMembers))
		for _, member := range value.objectMembers {
			result[member.key] = member.value.toAny()
		}
		return result
	case '[':
		result := make([]any, 0, len(value.arrayValues))
		for _, element := range value.arrayValues {
			result = append(result, element.toAny())
		}
		return result
	default:
		return value.scalar
	}
}

func parseJSONC(data []byte) (*jsoncValue, error) {
	parser := &jsoncParser{data: data}
	if bytes.HasPrefix(data, []byte{0xef, 0xbb, 0xbf}) {
		parser.pos = 3
	}
	if err := parser.skipTrivia(); err != nil {
		return nil, err
	}
	root, err := parser.parseValue()
	if err != nil {
		return nil, err
	}
	if root.kind != '{' {
		return nil, errors.New("OpenCode config root is not an object")
	}
	if err := parser.skipTrivia(); err != nil {
		return nil, err
	}
	if parser.pos != len(data) {
		return nil, errors.New("OpenCode config has trailing data")
	}
	return root, nil
}

func (parser *jsoncParser) parseValue() (*jsoncValue, error) {
	if err := parser.skipTrivia(); err != nil {
		return nil, err
	}
	if parser.pos >= len(parser.data) {
		return nil, errors.New("OpenCode config ended before a value")
	}
	switch parser.data[parser.pos] {
	case '{':
		return parser.parseObject()
	case '[':
		return parser.parseArray()
	case '"':
		start := parser.pos
		decoded, err := parser.parseString()
		if err != nil {
			return nil, err
		}
		return &jsoncValue{kind: 's', start: start, end: parser.pos, scalar: decoded}, nil
	default:
		start := parser.pos
		for parser.pos < len(parser.data) {
			current := parser.data[parser.pos]
			if current == ',' || current == ']' || current == '}' || current == ' ' || current == '\t' || current == '\r' || current == '\n' {
				break
			}
			if current == '/' && parser.pos+1 < len(parser.data) && (parser.data[parser.pos+1] == '/' || parser.data[parser.pos+1] == '*') {
				break
			}
			parser.pos++
		}
		if parser.pos == start {
			return nil, errors.New("OpenCode config contains an invalid value")
		}
		var scalar any
		if err := json.Unmarshal(parser.data[start:parser.pos], &scalar); err != nil {
			return nil, errors.New("OpenCode config contains an invalid JSON value")
		}
		return &jsoncValue{kind: 'v', start: start, end: parser.pos, scalar: scalar}, nil
	}
}

func (parser *jsoncParser) parseObject() (*jsoncValue, error) {
	start := parser.pos
	parser.pos++
	object := &jsoncValue{kind: '{', start: start}
	for {
		if err := parser.skipTrivia(); err != nil {
			return nil, err
		}
		if parser.pos >= len(parser.data) {
			return nil, errors.New("OpenCode config object was not closed")
		}
		if parser.data[parser.pos] == '}' {
			parser.pos++
			object.end = parser.pos
			return object, nil
		}
		keyStart := parser.pos
		key, err := parser.parseString()
		if err != nil {
			return nil, errors.New("OpenCode config object contains an invalid key")
		}
		if err := parser.skipTrivia(); err != nil {
			return nil, err
		}
		if parser.pos >= len(parser.data) || parser.data[parser.pos] != ':' {
			return nil, errors.New("OpenCode config object is missing a colon")
		}
		parser.pos++
		value, err := parser.parseValue()
		if err != nil {
			return nil, err
		}
		object.objectMembers = append(object.objectMembers, jsoncMember{key: key, keyStart: keyStart, value: value})
		if err := parser.skipTrivia(); err != nil {
			return nil, err
		}
		if parser.pos >= len(parser.data) {
			return nil, errors.New("OpenCode config object was not closed")
		}
		if parser.data[parser.pos] == '}' {
			parser.pos++
			object.end = parser.pos
			return object, nil
		}
		if parser.data[parser.pos] != ',' {
			return nil, errors.New("OpenCode config object is missing a comma")
		}
		parser.pos++
		if err := parser.skipTrivia(); err != nil {
			return nil, err
		}
		if parser.pos < len(parser.data) && parser.data[parser.pos] == '}' {
			parser.pos++
			object.end = parser.pos
			object.trailingComma = true
			return object, nil
		}
	}
}

func (parser *jsoncParser) parseArray() (*jsoncValue, error) {
	start := parser.pos
	parser.pos++
	array := &jsoncValue{kind: '[', start: start}
	for {
		if err := parser.skipTrivia(); err != nil {
			return nil, err
		}
		if parser.pos >= len(parser.data) {
			return nil, errors.New("OpenCode config array was not closed")
		}
		if parser.data[parser.pos] == ']' {
			parser.pos++
			array.end = parser.pos
			return array, nil
		}
		value, err := parser.parseValue()
		if err != nil {
			return nil, err
		}
		array.arrayValues = append(array.arrayValues, value)
		if err := parser.skipTrivia(); err != nil {
			return nil, err
		}
		if parser.pos >= len(parser.data) {
			return nil, errors.New("OpenCode config array was not closed")
		}
		if parser.data[parser.pos] == ']' {
			parser.pos++
			array.end = parser.pos
			return array, nil
		}
		if parser.data[parser.pos] != ',' {
			return nil, errors.New("OpenCode config array is missing a comma")
		}
		parser.pos++
		if err := parser.skipTrivia(); err != nil {
			return nil, err
		}
		if parser.pos < len(parser.data) && parser.data[parser.pos] == ']' {
			parser.pos++
			array.end = parser.pos
			array.trailingComma = true
			return array, nil
		}
	}
}

func (parser *jsoncParser) parseString() (string, error) {
	if parser.pos >= len(parser.data) || parser.data[parser.pos] != '"' {
		return "", errors.New("OpenCode config string was expected")
	}
	start := parser.pos
	parser.pos++
	escaped := false
	for parser.pos < len(parser.data) {
		current := parser.data[parser.pos]
		parser.pos++
		if escaped {
			escaped = false
			continue
		}
		if current == '\\' {
			escaped = true
			continue
		}
		if current == '"' {
			var decoded string
			if err := json.Unmarshal(parser.data[start:parser.pos], &decoded); err != nil {
				return "", errors.New("OpenCode config contains an invalid string")
			}
			return decoded, nil
		}
		if current < 0x20 {
			return "", errors.New("OpenCode config contains a control character in a string")
		}
	}
	return "", errors.New("OpenCode config string was not closed")
}

func (parser *jsoncParser) skipTrivia() error {
	for parser.pos < len(parser.data) {
		current := parser.data[parser.pos]
		if current == ' ' || current == '\t' || current == '\r' || current == '\n' {
			parser.pos++
			continue
		}
		if current != '/' || parser.pos+1 >= len(parser.data) {
			return nil
		}
		switch parser.data[parser.pos+1] {
		case '/':
			parser.pos += 2
			for parser.pos < len(parser.data) && parser.data[parser.pos] != '\n' && parser.data[parser.pos] != '\r' {
				parser.pos++
			}
		case '*':
			parser.pos += 2
			closed := false
			for parser.pos+1 < len(parser.data) {
				if parser.data[parser.pos] == '*' && parser.data[parser.pos+1] == '/' {
					parser.pos += 2
					closed = true
					break
				}
				parser.pos++
			}
			if !closed {
				return errors.New("OpenCode config comment was not closed")
			}
		default:
			return nil
		}
	}
	return nil
}

func jsoncIndentAt(data []byte, position int) string {
	if position > len(data) {
		position = len(data)
	}
	lineStart := bytes.LastIndexByte(data[:position], '\n') + 1
	indentEnd := lineStart
	for indentEnd < position && (data[indentEnd] == ' ' || data[indentEnd] == '\t') {
		indentEnd++
	}
	return string(data[lineStart:indentEnd])
}

func jsoncChildIndent(data []byte, object *jsoncValue) string {
	if len(object.objectMembers) > 0 {
		return jsoncIndentAt(data, object.objectMembers[0].keyStart)
	}
	return jsoncIndentAt(data, object.start) + "  "
}

func mustJSON(value any) []byte {
	encoded, _ := json.Marshal(value)
	return encoded
}

func opencodeConfigPath(home string) string {
	jsonc := filepath.Join(home, ".config", "opencode", "opencode.jsonc")
	jsonConfig := filepath.Join(home, ".config", "opencode", "opencode.json")
	if _, err := os.Stat(jsonc); err == nil {
		return jsonc
	}
	if _, err := os.Stat(jsonConfig); err == nil {
		return jsonConfig
	}
	return jsonc
}
