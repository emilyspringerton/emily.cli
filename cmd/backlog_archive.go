// cmd/backlog_archive.go — emily backlog archive + emily backlog compress
//
// archive: moves all [x] completed items from numbered sections into DONE.md,
//          keeping BACKLOG.md focused on open work only.
//
// compress: generates EMILY/GOLDEN.md — what Emily reads to know her priorities.
//           At most goldenMaxBytes; newest founder direction first. See backlog_golden.go.

package cmd

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	fp "path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/emilyspringerton/emily-cli/internal/config"
)

// runBacklogArchive moves [x] items from numbered sections to DONE.md.
func runBacklogArchive(args []string) int {
	fs := flag.NewFlagSet("backlog archive", flag.ContinueOnError)
	dryRun := fs.Bool("dry-run", false, "show what would be archived without writing")
	noCommit := fs.Bool("no-commit", false, "skip git commit")

	if err := fs.Parse(args); err != nil {
		return 1
	}

	cfg, err := config.Resolve()
	if err != nil {
		fmt.Fprintf(os.Stderr, "config: %v\n", err)
		return 1
	}

	backlogPath := fp.Join(cfg.EmilyRoot, "BACKLOG.md")
	donePath := fp.Join(cfg.EmilyRoot, "DONE.md")

	raw, err := os.ReadFile(backlogPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "read BACKLOG.md: %v\n", err)
		return 3
	}

	sections := extractSections(string(raw))
	type doneSection struct {
		name  string
		items []string
	}
	var toArchive []doneSection
	total := 0

	for _, s := range sections {
		doneItems, n := doneItemLines(s.lines)
		total += n
		if len(doneItems) > 0 {
			toArchive = append(toArchive, doneSection{name: s.header, items: doneItems})
		}
	}

	if total == 0 {
		fmt.Println("  Nothing to archive — no [x] items in numbered sections.")
		return 0
	}

	fmt.Printf("\n◈ BACKLOG ARCHIVE | %s\n", time.Now().Format("2006-01-02 15:04"))
	fmt.Printf("  archiving %d completed items to DONE.md\n\n", total)

	if *dryRun {
		for _, s := range toArchive {
			fmt.Printf("  [%s]\n", s.name)
			for _, item := range s.items {
				fmt.Printf("    %s\n", truncate(item, 90))
			}
		}
		return 0
	}

	// Build DONE.md append block.
	var doneBlock strings.Builder
	doneBlock.WriteString(fmt.Sprintf("\n## Archived %s\n\n", time.Now().UTC().Format("2006-01-02")))
	for _, s := range toArchive {
		doneBlock.WriteString(fmt.Sprintf("### %s\n\n", s.name))
		for _, item := range s.items {
			doneBlock.WriteString(item + "\n")
		}
		doneBlock.WriteString("\n")
	}

	// Append to DONE.md (create if needed).
	existingDone, _ := os.ReadFile(donePath)
	if len(existingDone) == 0 {
		existingDone = []byte("# EMILY PRIME — DONE ARCHIVE\n*Completed items moved from BACKLOG.md. Git-authoritative.*\n")
	}
	if err := os.WriteFile(donePath, append(existingDone, []byte(doneBlock.String())...), 0644); err != nil {
		fmt.Fprintf(os.Stderr, "write DONE.md: %v\n", err)
		return 3
	}

	// Strip [x] items from BACKLOG.md.
	newBacklog := stripDoneItems(string(raw))
	if err := os.WriteFile(backlogPath, []byte(newBacklog), 0644); err != nil {
		fmt.Fprintf(os.Stderr, "write BACKLOG.md: %v\n", err)
		return 3
	}

	if !*noCommit {
		exec.Command("git", "-C", cfg.EmilyRoot, "add", "BACKLOG.md", "DONE.md").Run()
		msg := fmt.Sprintf("backlog: archive %d completed items → DONE.md (%s)", total, time.Now().UTC().Format("2006-01-02"))
		// Real gap found and fixed 2026-08-10 (founder: "ensure the entire monorepo always
		// gets that session id in all commits") -- same fix already applied to
		// gitCommitBacklog/changelog's own commit paths, missing here until now.
		if tag := currentSessionTag(cfg.EmilyRoot); tag != "" {
			msg = msg + "\n\nSession: " + tag
		}
		out, err := exec.Command("git", "-C", cfg.EmilyRoot, "commit", "-m", msg).CombinedOutput()
		if err != nil && !strings.Contains(string(out), "nothing to commit") {
			fmt.Fprintf(os.Stderr, "git commit: %v (continuing)\n", err)
		} else {
			fmt.Printf("  ✓ committed BACKLOG.md + DONE.md\n")
		}
	}

	fmt.Printf("  Done. Archived: %d items\n\n", total)
	return 0
}

// runBacklogCompress generates EMILY/GOLDEN.md — a dense context view.
func runBacklogCompress(args []string) int {
	fs := flag.NewFlagSet("backlog compress", flag.ContinueOnError)
	noCommit := fs.Bool("no-commit", false, "skip git commit")
	outPath := fs.String("out", "", "output path (default: EMILY/GOLDEN.md)")

	if err := fs.Parse(args); err != nil {
		return 1
	}

	cfg, err := config.Resolve()
	if err != nil {
		fmt.Fprintf(os.Stderr, "config: %v\n", err)
		return 1
	}

	backlogPath := fp.Join(cfg.EmilyRoot, "BACKLOG.md")
	goldenPath := fp.Join(cfg.EmilyRoot, "GOLDEN.md")
	if *outPath != "" {
		goldenPath = *outPath
	}

	raw, err := os.ReadFile(backlogPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "read BACKLOG.md: %v\n", err)
		return 3
	}

	golden, totalOpen, intakeOpen := buildGolden(string(raw), time.Now().UTC())
	if err := os.WriteFile(goldenPath, []byte(golden), 0644); err != nil {
		fmt.Fprintf(os.Stderr, "write GOLDEN.md: %v\n", err)
		return 3
	}

	if !*noCommit {
		exec.Command("git", "-C", cfg.EmilyRoot, "add", "GOLDEN.md").Run()
		msg := fmt.Sprintf("emily: compress → GOLDEN.md (%d open, %d intake) %s",
			totalOpen, intakeOpen, time.Now().UTC().Format("2006-01-02"))
		if tag := currentSessionTag(cfg.EmilyRoot); tag != "" {
			msg = msg + "\n\nSession: " + tag
		}
		exec.Command("git", "-C", cfg.EmilyRoot, "commit", "-m", msg).Run()
	}

	fmt.Printf("  ✓ GOLDEN.md written (%d open items, %d intake, ~%d tokens)\n",
		totalOpen, intakeOpen, len(golden)/4)
	return 0
}

// ---------------------------------------------------------------------------
// BACKLOG.md parsing helpers (shared with backlog_promote.go)
// ---------------------------------------------------------------------------

type backlogSection struct {
	header string   // e.g. "SECTION 1: FOUNDATION (current sprint)"
	lines  []string // all non-header lines in this section
}

// Older headers read "## SECTION 12: NAME"; since autumn 2026 they read
// "## SECTION 672 — Founder real-time ..." or use " -- ".
var sectionHeaderRe = regexp.MustCompile(`^## (SECTION \d+(?:-\d+)?(?::| +(?:—|–|--?)) *.+)$`)

// extractSections parses every numbered section of BACKLOG.md. Any other "## "
// heading (INTAKE QUEUE, BACKLOG PROTOCOL, ...) closes the current section, but
// parsing carries on: hundreds of sections come after the first intake queue.
func extractSections(content string) []backlogSection {
	var sections []backlogSection
	var cur *backlogSection

	for _, line := range strings.Split(content, "\n") {
		if m := sectionHeaderRe.FindStringSubmatch(line); m != nil {
			if cur != nil {
				sections = append(sections, *cur)
			}
			cur = &backlogSection{header: m[1]}
			continue
		}
		if strings.HasPrefix(line, "## ") {
			if cur != nil {
				sections = append(sections, *cur)
				cur = nil
			}
			continue
		}
		if cur != nil {
			cur.lines = append(cur.lines, line)
		}
	}
	if cur != nil {
		sections = append(sections, *cur)
	}
	return sections
}

// doneItemLines returns every line stripDoneItems would drop from a section (each
// "- [x]" line with its indented continuation lines), and how many items they are.
func doneItemLines(lines []string) (out []string, items int) {
	inDone := false
	for _, line := range lines {
		switch {
		case strings.HasPrefix(line, "- [x]"):
			inDone = true
			items++
			out = append(out, line)
		case inDone && (strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t")):
			out = append(out, line)
		default:
			inDone = false
		}
	}
	return out, items
}

// stripDoneItems removes all "- [x]" lines and their continuation lines from numbered sections.
// A continuation line is any indented line (starts with spaces/tab) that follows a [x] item,
// with no blank line separator.
func stripDoneItems(content string) string {
	var out []string
	inNumberedSection := false
	inDoneItem := false // true while consuming continuation lines of a [x] item

	for _, line := range strings.Split(content, "\n") {
		if sectionHeaderRe.MatchString(line) {
			inNumberedSection = true
			inDoneItem = false
		} else if strings.HasPrefix(line, "## ") {
			inNumberedSection = false
			inDoneItem = false
		}

		if inNumberedSection {
			if strings.HasPrefix(line, "- [x]") {
				inDoneItem = true
				continue // drop the [x] line
			}
			if inDoneItem {
				// Continuation lines are indented (start with space/tab).
				if strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") {
					continue // drop continuation line
				}
				// Blank line ends the done item block.
				inDoneItem = false
			}
		}
		out = append(out, line)
	}
	result := strings.Join(out, "\n")
	for strings.Contains(result, "\n\n\n") {
		result = strings.ReplaceAll(result, "\n\n\n", "\n\n")
	}
	return result
}

// extractSectionShortName returns e.g. "S3:SYSTEM_OBS" from the section header.
func extractSectionShortName(header string) string {
	re := regexp.MustCompile(`SECTION (\d+):\s+(\S+)`)
	m := re.FindStringSubmatch(header)
	if m == nil {
		return header
	}
	name := m[2]
	if len(name) > 10 {
		name = name[:10]
	}
	return fmt.Sprintf("S%s:%s", m[1], name)
}

// compactBacklogLine strips markdown from a backlog item line for dense display.
func compactBacklogLine(line string) string {
	line = strings.TrimPrefix(line, "- [ ] ")
	line = strings.TrimPrefix(line, "- [x] ")
	line = regexp.MustCompile(`\*\*(.+?)\*\*`).ReplaceAllString(line, "$1")
	return truncate(line, 100)
}
