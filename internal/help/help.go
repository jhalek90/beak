// Package help holds the text of `beak help` pages, embedded in the binary.
package help

import (
	"embed"
	"sort"
	"strings"
)

//go:embed topics/*
var files embed.FS

// Topic gives a help page by name, or false if there is none.
func Topic(name string) (string, bool) {
	for _, ext := range []string{".txt", ".md"} {
		b, err := files.ReadFile("topics/" + name + ext)
		if err == nil {
			return string(b), true
		}
	}
	return "", false
}

// Topics lists the topic names.
func Topics() []string {
	entries, _ := files.ReadDir("topics")
	var names []string
	for _, e := range entries {
		n := e.Name()
		names = append(names, strings.TrimSuffix(strings.TrimSuffix(n, ".txt"), ".md"))
	}
	sort.Strings(names)
	return names
}
