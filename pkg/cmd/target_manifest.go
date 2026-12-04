package cmd

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"github.com/pelletier/go-toml/v2"
	"github.com/pelletier/go-toml/v2/unstable"
)

func addManifestTarget(path, target string) (bool, error) {
	resolvedPath, err := filepath.EvalSymlinks(path)
	if err != nil {
		return false, fmt.Errorf("read Spin manifest %s: %w", path, err)
	}
	info, err := os.Stat(resolvedPath)
	if err != nil {
		return false, fmt.Errorf("read Spin manifest %s: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return false, fmt.Errorf("Spin manifest %s must be a regular file", path)
	}
	content, err := os.ReadFile(resolvedPath)
	if err != nil {
		return false, fmt.Errorf("read Spin manifest %s: %w", path, err)
	}
	updated, changed, err := insertManifestTarget(content, target)
	if err != nil {
		return false, fmt.Errorf("update Spin manifest %s: %w", path, err)
	}
	if !changed {
		return false, nil
	}

	temp, err := os.CreateTemp(filepath.Dir(resolvedPath), ".spin-target-*.tmp")
	if err != nil {
		return false, fmt.Errorf("create temporary Spin manifest: %w", err)
	}
	defer os.Remove(temp.Name())
	if err := temp.Chmod(info.Mode().Perm()); err != nil {
		temp.Close()
		return false, fmt.Errorf("set Spin manifest permissions: %w", err)
	}
	if _, err := temp.Write(updated); err != nil {
		temp.Close()
		return false, fmt.Errorf("write Spin manifest: %w", err)
	}
	if err := temp.Close(); err != nil {
		return false, fmt.Errorf("close Spin manifest: %w", err)
	}
	if err := os.Rename(temp.Name(), resolvedPath); err != nil {
		return false, fmt.Errorf("replace Spin manifest %s: %w", path, err)
	}
	return true, nil
}

func insertManifestTarget(content []byte, target string) ([]byte, bool, error) {
	var manifest struct {
		Version     int64          `toml:"spin_manifest_version"`
		Application map[string]any `toml:"application"`
	}
	if err := toml.Unmarshal(content, &manifest); err != nil {
		return nil, false, fmt.Errorf("invalid TOML: %w", err)
	}
	name, ok := manifest.Application["name"].(string)
	if manifest.Version != 2 || !ok || name == "" {
		return nil, false, fmt.Errorf("expected a version 2 Spin manifest with an application name")
	}
	existing, hasTargets := manifest.Application["targets"]
	if hasTargets {
		targets, ok := existing.([]any)
		if !ok {
			return nil, false, fmt.Errorf("application.targets must be an array")
		}
		for _, entry := range targets {
			if value, ok := entry.(string); ok && value == target {
				return content, false, nil
			}
		}
	}

	quoted := strconv.Quote(target)
	newline := "\n"
	if bytes.Contains(content, []byte("\r\n")) {
		newline = "\r\n"
	}
	parser := unstable.Parser{}
	parser.Reset(content)
	var table []string
	headerOffset, inlineOffset := -1, -1
	arrayOffset, arrayCount := -1, 0
	for parser.NextExpression() {
		expr := parser.Expression()
		switch expr.Kind {
		case unstable.Table, unstable.ArrayTable:
			table, _ = tomlKey(expr)
			if expr.Kind == unstable.Table && equalKey(table, "application") {
				_, end := tomlKey(expr)
				lineEnd := bytes.IndexByte(content[end:], '\n')
				if lineEnd < 0 {
					headerOffset = len(content)
				} else {
					headerOffset = end + lineEnd + 1
				}
			}
		case unstable.KeyValue:
			findManifestTarget(expr, table, content, &arrayOffset, &arrayCount, &inlineOffset)
		}
	}
	if err := parser.Error(); err != nil {
		return nil, false, err
	}

	var offset int
	var addition string
	switch {
	case hasTargets:
		if arrayOffset < 0 {
			return nil, false, fmt.Errorf("cannot locate application.targets array")
		}
		offset, addition = arrayOffset+1, quoted
		if arrayCount > 0 {
			addition += ","
			if offset < len(content) && content[offset] != ' ' && content[offset] != '\t' && content[offset] != '\r' && content[offset] != '\n' && content[offset] != '#' {
				addition += " "
			}
		}
	case inlineOffset >= 0:
		offset, addition = inlineOffset+1, "targets = ["+quoted+"], "
	case headerOffset >= 0:
		offset, addition = headerOffset, "targets = ["+quoted+"]"+newline
		if offset == len(content) && (offset == 0 || content[offset-1] != '\n') {
			addition = newline + addition
		}
	default:
		offset, addition = 0, "application.targets = ["+quoted+"]"+newline
	}
	updated := make([]byte, 0, len(content)+len(addition))
	updated = append(updated, content[:offset]...)
	updated = append(updated, addition...)
	updated = append(updated, content[offset:]...)
	if err := toml.Unmarshal(updated, &manifest); err != nil {
		return nil, false, fmt.Errorf("updated manifest is invalid: %w", err)
	}
	return updated, true, nil
}

func tomlKey(node *unstable.Node) ([]string, int) {
	var keys []string
	var end int
	iter := node.Key()
	for iter.Next() {
		key := iter.Node()
		keys = append(keys, string(key.Data))
		end = int(key.Raw.Offset + key.Raw.Length)
	}
	return keys, end
}

func equalKey(key []string, parts ...string) bool {
	if len(key) != len(parts) {
		return false
	}
	for i := range key {
		if key[i] != parts[i] {
			return false
		}
	}
	return true
}

func findManifestTarget(node *unstable.Node, prefix []string, content []byte, arrayOffset, arrayCount, inlineOffset *int) {
	key, end := tomlKey(node)
	path := append(append([]string(nil), prefix...), key...)
	value := node.Value()
	if equalKey(path, "application") && value.Kind == unstable.InlineTable {
		*inlineOffset = int(value.Raw.Offset)
	}
	if equalKey(path, "application", "targets") && value.Kind == unstable.Array {
		i := end
		for i < len(content) && (content[i] == ' ' || content[i] == '\t') {
			i++
		}
		if i < len(content) && content[i] == '=' {
			i++
			for i < len(content) && (content[i] == ' ' || content[i] == '\t') {
				i++
			}
			if i < len(content) && content[i] == '[' {
				*arrayOffset = i
				children := value.Children()
				for children.Next() {
					if children.Node().Kind != unstable.Comment {
						*arrayCount++
					}
				}
			}
		}
	}
	if value.Kind == unstable.InlineTable {
		children := value.Children()
		for children.Next() {
			findManifestTarget(children.Node(), path, content, arrayOffset, arrayCount, inlineOffset)
		}
	}
}
