package config

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf16"
)

const (
	propertySpace       = " \t\f"
	unicodeEscapeDigits = 4
)

var (
	errMalformedEscape = errors.New(`malformed \u escape`)

	propertyEscapes = map[rune]rune{'t': '\t', 'n': '\n', 'r': '\r', 'f': '\f'}
)

func parseJavaProperties(content string) (map[string]string, error) {
	values := map[string]string{}
	for _, line := range logicalLines(content) {
		escapedKey, escapedValue := splitProperty(line)
		key, err := unescapeProperty(escapedKey)
		if err != nil {
			return nil, err
		}
		if values[key], err = unescapeProperty(escapedValue); err != nil {
			return nil, fmt.Errorf("%s: %w", key, err)
		}
	}
	return values, nil
}

func logicalLines(content string) []string {
	var lines []string
	continued := false
	for line := range strings.SplitSeq(strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(content), "\n") {
		line = strings.TrimLeft(line, propertySpace)
		if !continued && (line == "" || line[0] == '#' || line[0] == '!') {
			continue
		}
		continues := continuesOnNextLine(line)
		if continues {
			line = line[:len(line)-1]
		}
		if continued {
			lines[len(lines)-1] += line
		} else {
			lines = append(lines, line)
		}
		continued = continues
	}
	return lines
}

func continuesOnNextLine(line string) bool {
	backslashes := len(line) - len(strings.TrimRight(line, `\`))
	return backslashes%2 == 1
}

func splitProperty(line string) (key, value string) {
	end := 0
	for end < len(line) && !strings.ContainsRune("=:"+propertySpace, rune(line[end])) {
		if line[end] == '\\' {
			end++
		}
		end++
	}
	end = min(end, len(line))
	value = strings.TrimLeft(line[end:], propertySpace)
	if value != "" && (value[0] == '=' || value[0] == ':') {
		value = strings.TrimLeft(value[1:], propertySpace)
	}
	return line[:end], value
}

func unescapeProperty(s string) (string, error) {
	var units []uint16
	runes := []rune(s)
	for i := 0; i < len(runes); i++ {
		if runes[i] != '\\' || i+1 == len(runes) {
			units = append(units, uint16(runes[i]))
			continue
		}
		i++
		if runes[i] == 'u' {
			unit, err := parseUnicodeEscape(runes[i+1:])
			if err != nil {
				return "", err
			}
			units = append(units, unit)
			i += unicodeEscapeDigits
		} else if escaped, found := propertyEscapes[runes[i]]; found {
			units = append(units, uint16(escaped))
		} else {
			units = append(units, uint16(runes[i]))
		}
	}
	return string(utf16.Decode(units)), nil
}

func parseUnicodeEscape(runes []rune) (uint16, error) {
	if len(runes) < unicodeEscapeDigits {
		return 0, errMalformedEscape
	}
	unit, err := strconv.ParseUint(string(runes[:unicodeEscapeDigits]), 16, 16)
	if err != nil {
		return 0, errMalformedEscape
	}
	return uint16(unit), nil
}
