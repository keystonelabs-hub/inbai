// Copyright 2026 Keystone Labs ApS
// SPDX-License-Identifier: Apache-2.0

// Command docscheck checks public Markdown for a status line, broken relative links, and planning-note leaks.
package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
)

const forbidden = ".private"

// aiInstallPage is the guide written for AI assistants. Its commands are not
// its own: each one must also stand in a guide a person reads, so the two
// cannot drift apart.
const aiInstallPage = "docs/guides/ai-install.md"

var aiInstallSources = []string{"public-host.md", "install.md", "domain-setup.md", "quickstart.md"}

var linkRE = regexp.MustCompile(`\[[^\]]*\]\(([^)\s]+)`)

func main() {
	root, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	problems := check(root)
	for _, problem := range problems {
		fmt.Println(problem)
	}
	if len(problems) > 0 {
		os.Exit(1)
	}
}

func check(root string) []string {
	var problems []string
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		name := entry.Name()
		if entry.IsDir() {
			if name == ".git" || name == ".private" || name == "bin" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(name, ".md") {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		text := string(body)
		if strings.Contains(text, forbidden) {
			problems = append(problems, rel+": mentions a gitignored planning path")
		}
		if !strings.Contains(text, "Status:") {
			problems = append(problems, rel+": missing status line")
		}
		problems = append(problems, links(path, rel, text)...)
		return nil
	})
	if err != nil {
		problems = append(problems, err.Error())
	}
	problems = append(problems, aiInstall(root)...)
	return problems
}

// aiInstall checks that every command line in a sh block of the AI install
// page also stands in a sh block of one of the source guides. It does nothing
// while the page does not exist.
func aiInstall(root string) []string {
	body, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(aiInstallPage)))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return []string{aiInstallPage + ": " + err.Error()}
	}
	known := map[string]bool{}
	for _, name := range aiInstallSources {
		guide, err := os.ReadFile(filepath.Join(root, "docs", "guides", name))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return []string{"docs/guides/" + name + ": " + err.Error()}
		}
		for _, cmd := range shCommands(string(guide)) {
			known[cmd.text] = true
		}
	}
	var problems []string
	for _, cmd := range shCommands(string(body)) {
		if !known[cmd.text] {
			problems = append(problems, fmt.Sprintf("%s:%d: command not in a sh block of %s: %s",
				aiInstallPage, cmd.line, strings.Join(aiInstallSources, ", "), cmd.text))
		}
	}
	return problems
}

type command struct {
	line int
	text string
}

// shCommands returns the command lines of the sh fenced blocks in text. A
// command line is one line with spaces trimmed. Blank lines and lines that
// start with # are not commands. A line that ends in a backslash continues on
// the next line; the parts are trimmed and joined with one space into one
// command, and its line number is the first line. The text is compared as
// written, so a placeholder such as example.com must match exactly.
func shCommands(text string) []command {
	var cmds []command
	inSh, inOther := false, false
	var parts []string
	start := 0
	flush := func() {
		if len(parts) > 0 {
			cmds = append(cmds, command{line: start, text: strings.Join(parts, " ")})
			parts = nil
		}
	}
	for i, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "```") {
			flush()
			if inSh || inOther {
				inSh, inOther = false, false
			} else if line == "```sh" {
				inSh = true
			} else {
				inOther = true
			}
			continue
		}
		if !inSh {
			continue
		}
		if len(parts) == 0 && (line == "" || strings.HasPrefix(line, "#")) {
			continue
		}
		if len(parts) == 0 {
			start = i + 1
		}
		if rest, ok := strings.CutSuffix(line, "\\"); ok {
			parts = append(parts, strings.TrimSpace(rest))
			continue
		}
		parts = append(parts, line)
		flush()
	}
	flush()
	return cmds
}

func links(path, rel, text string) []string {
	var problems []string
	for _, match := range linkRE.FindAllStringSubmatch(text, -1) {
		raw := match[1]
		if strings.HasPrefix(raw, "http://") || strings.HasPrefix(raw, "https://") || strings.HasPrefix(raw, "mailto:") {
			continue
		}
		target, fragment, _ := strings.Cut(raw, "#")
		dest := path
		if target != "" {
			dest = filepath.Clean(filepath.Join(filepath.Dir(path), target))
			if _, err := os.Stat(dest); err != nil {
				problems = append(problems, rel+": broken link "+raw)
				continue
			}
			if !strings.HasSuffix(dest, ".md") {
				continue
			}
		}
		if fragment == "" {
			continue
		}
		linked, err := os.ReadFile(dest)
		if err != nil {
			problems = append(problems, rel+": broken link "+raw)
			continue
		}
		if !hasHeading(string(linked), fragment) {
			problems = append(problems, rel+": missing heading #"+fragment)
		}
	}
	return problems
}

func hasHeading(text, fragment string) bool {
	for line := range strings.SplitSeq(text, "\n") {
		if !strings.HasPrefix(line, "#") {
			continue
		}
		title := strings.TrimSpace(strings.TrimLeft(line, "#"))
		if slug(title) == fragment {
			return true
		}
	}
	return false
}

func slug(title string) string {
	var b strings.Builder
	hyphen := false
	for _, r := range strings.ToLower(title) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' {
			b.WriteRune(r)
			hyphen = false
			continue
		}
		if (r == ' ' || r == '-') && b.Len() > 0 && !hyphen {
			b.WriteByte('-')
			hyphen = true
		}
	}
	return strings.TrimRight(b.String(), "-")
}
