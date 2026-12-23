// Package i18n reads MC gettext catalogs without requiring a C runtime.
package i18n

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"mc-go/internal/profile"
)

// messages is read once at startup. MC installs its gettext catalogs separately
// from skins, so switching skins cannot change the interface language.
var messages = loadMessages()

// Locale selects translated data files such as the help manual. MC only
// uses LANGUAGE for gettext messages, not for files with a locale suffix.
func Locale() string {
	locale := os.Getenv("LC_ALL")
	if locale == "" {
		locale = os.Getenv("LC_MESSAGES")
	}
	if locale == "" {
		locale = os.Getenv("LANG")
	}
	if strings.ContainsAny(locale, "/\\") {
		return ""
	}
	return locale
}

// loadMessages honors LANGUAGE except in the C and POSIX locales.
func loadMessages() map[string]string {
	locale, _, _ := strings.Cut(Locale(), ".")
	if locale == "" || locale == "C" || locale == "POSIX" {
		return nil
	}
	langs := os.Getenv("LANGUAGE")
	if langs == "" {
		langs = locale
	}
	for _, lang := range strings.Split(langs, ":") {
		if lang == "C" {
			break
		}
		if lang == "" || lang == ".." || filepath.Base(lang) != lang {
			continue
		}
		base, _, _ := strings.Cut(lang, "_")
		for _, code := range []string{lang, base} {
			root := profile.Prefix + "/share/locale"
			if data, err := os.ReadFile(filepath.Join(root, code, "LC_MESSAGES", "mc.mo")); err == nil {
				// Some regional catalogs contain only a metadata header.
				if m := catalog(data); len(m) > 1 || len(m) == 1 && m[""] == "" {
					return m
				}
			}
			if lang == base {
				break
			}
		}
	}
	return nil
}

// catalog reads the two parallel string tables in a GNU MO file. Each entry
// stores a byte length and an absolute offset. Check both tables before indexing
// and keep the header and NUL-separated plural entries for Plural.
func catalog(data []byte) map[string]string {
	if len(data) < 28 {
		return nil
	}
	var order binary.ByteOrder = binary.LittleEndian
	if order.Uint32(data) != 0x950412de {
		order = binary.BigEndian
	}
	if order.Uint32(data) != 0x950412de || order.Uint32(data[4:])>>16 > 1 {
		return nil
	}
	word := func(i int) int { return int(order.Uint32(data[i:])) }
	n, ids, values := word(8), word(12), word(16)
	for _, offset := range []int{ids, values} {
		if offset < 0 || n < 0 || n > (len(data)-offset)/8 || offset > len(data) {
			return nil
		}
	}
	// The input can be truncated even if the directory itself is intact.
	read := func(i int) string {
		size, start := word(i), word(i+4)
		if start < 0 || size < 0 || size > len(data)-start {
			return ""
		}
		return string(data[start : start+size])
	}
	m := map[string]string{}
	for i := 0; i < n; i++ {
		key, value := read(ids+8*i), read(values+8*i)
		if value != "" && utf8.ValidString(key) && utf8.ValidString(value) {
			// S-Lang displays a zero-width non-joiner as a single dot.
			// Normalize only catalog text, never filenames or input fields.
			m[key] = strings.ReplaceAll(value, "\u200c", ".")
		}
	}
	return m
}

// Text removes the context prefix from both translated and fallback labels.
func Text(key string) string {
	key = Translate(key)
	if _, label, ok := strings.Cut(key, "|"); ok {
		return label
	}
	return key
}

// Translate looks up a literal message without treating a pipe in a path,
// command or error as a gettext context separator.
func Translate(key string) string {
	if key != "" && messages[key] != "" {
		return messages[key]
	}
	return key
}

// Format converts the C integer sizes in MC's translated printf templates
// before Go formats the values. Arguments themselves are never translated.
func Format(key string) string {
	return strings.ReplaceAll(strings.ReplaceAll(Translate(key), "%zu", "%d"), "%lu", "%d")
}
