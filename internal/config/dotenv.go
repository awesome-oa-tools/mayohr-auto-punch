package config

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"
)

// LoadDotEnv sets the variables of each file that exists, in order. A variable
// that the environment, or an earlier file, already sets keeps its value, as in
// the dotenv package of Node.js that version 1 used. It returns the files it
// read.
func LoadDotEnv(paths ...string) ([]string, error) {
	var loaded []string
	for _, p := range paths {
		f, err := os.Open(p)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return loaded, err
		}
		vars, err := parseDotEnv(f)
		f.Close()
		if err != nil {
			return loaded, fmt.Errorf("%s: %w", p, err)
		}
		for _, kv := range vars {
			if _, set := os.LookupEnv(kv[0]); !set {
				os.Setenv(kv[0], kv[1])
			}
		}
		loaded = append(loaded, p)
	}
	return loaded, nil
}

// parseDotEnv reads KEY=VALUE lines. It accepts comments, blank lines, an
// "export " prefix, and values in double quotes (with \n, \" and \\ escapes),
// in single quotes (taken as they are) or bare (up to a " #" comment).
func parseDotEnv(r io.Reader) ([][2]string, error) {
	var vars [][2]string
	sc := bufio.NewScanner(r)
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		key, raw, ok := strings.Cut(line, "=")
		key = strings.TrimSpace(key)
		if !ok || key == "" || strings.ContainsAny(key, " \t") {
			// The line is not quoted, because it can hold a secret.
			return nil, fmt.Errorf("line %d is not KEY=VALUE", n)
		}
		value, err := parseValue(strings.TrimSpace(raw))
		if err != nil {
			return nil, fmt.Errorf("line %d (%s): %w", n, key, err)
		}
		vars = append(vars, [2]string{key, value})
	}
	return vars, sc.Err()
}

func parseValue(raw string) (string, error) {
	switch {
	case strings.HasPrefix(raw, `"`):
		var b strings.Builder
		for i := 1; i < len(raw); i++ {
			c := raw[i]
			switch {
			case c == '"':
				return b.String(), nil
			case c == '\\' && i+1 < len(raw):
				i++
				switch raw[i] {
				case 'n':
					b.WriteByte('\n')
				case 't':
					b.WriteByte('\t')
				default:
					b.WriteByte(raw[i])
				}
			default:
				b.WriteByte(c)
			}
		}
		return "", fmt.Errorf("no closing double quote")
	case strings.HasPrefix(raw, "'"):
		end := strings.IndexByte(raw[1:], '\'')
		if end < 0 {
			return "", fmt.Errorf("no closing single quote")
		}
		return raw[1 : end+1], nil
	default:
		if i := strings.Index(raw, " #"); i >= 0 {
			raw = raw[:i]
		}
		return strings.TrimSpace(raw), nil
	}
}
