// cmd/backlog_dedupe.go — emily backlog dedupe
//
// Intake items come from observations, and each carries its observation's timestamp.
// When the curate state file was lost (Sept 2026) the same observations were curated
// again, some of them after the first copy had been finished. dedupe moves an open
// item out of BACKLOG.md only if another line has the same timestamp AND the same
// opening words, and that line is either marked done or an earlier open copy.
// Nothing is deleted: every moved line goes to docs/archive/ word for word.

package cmd

import (
	"flag"
	"fmt"
	"os"
	fp "path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/emilyspringerton/emily-cli/internal/config"
)

var (
	obsStampRe = regexp.MustCompile("(?:obs `|Obs: )(20[0-9T:\\-]+Z?)")
	nonWordRe  = regexp.MustCompile(`[\s\p{P}\p{S}]+`)
)

// obsKey identifies the observation behind a backlog line, or "" if it has none.
func obsKey(line string) string {
	at := obsStampRe.FindStringSubmatchIndex(line)
	if at == nil {
		return ""
	}
	text := line[:at[0]] // what follows the stamp (dates, status) differs between copies
	if i := strings.Index(text, "] "); i >= 0 {
		text = text[i+2:]
	}
	r := []rune(strings.TrimSpace(nonWordRe.ReplaceAllString(strings.ToLower(text), " ")))
	if len(r) > 45 {
		r = r[:45]
	}
	return line[at[2]:at[3]] + "|" + string(r)
}

// knownObsKeys returns the observations already recorded in BACKLOG.md, DONE.md and
// the dedupe archives, whether open or done.
func knownObsKeys(emilyRoot string) map[string]bool {
	files := []string{fp.Join(emilyRoot, "BACKLOG.md"), fp.Join(emilyRoot, "DONE.md")}
	archives, _ := fp.Glob(fp.Join(emilyRoot, "docs", "archive", "backlog-repeats-*.md"))
	known := map[string]bool{}
	for _, f := range append(files, archives...) {
		raw, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		for _, l := range strings.Split(string(raw), "\n") {
			if openItemRe.MatchString(l) || doneItemRe.MatchString(l) {
				if k := obsKey(l); k != "" {
					known[k] = true
				}
			}
		}
	}
	return known
}

// dedupeBacklog splits the backlog into what stays and the open lines that repeat another item.
func dedupeBacklog(content string) (kept string, finished, repeats []string) {
	lines := strings.Split(content, "\n")
	done := map[string]bool{}
	for _, l := range lines {
		if doneItemRe.MatchString(l) {
			if k := obsKey(l); k != "" {
				done[k] = true
			}
		}
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(lines))
	for i, l := range lines {
		if strings.HasPrefix(l, "- [ ] ") {
			k := obsKey(l)
			// An item with notes under it is more than a bare copy: leave it alone.
			hasNotes := i+1 < len(lines) && (strings.HasPrefix(lines[i+1], " ") || strings.HasPrefix(lines[i+1], "\t"))
			if k != "" && !hasNotes {
				if done[k] {
					finished = append(finished, l)
					continue
				}
				if seen[k] {
					repeats = append(repeats, l)
					continue
				}
			}
			if k != "" {
				seen[k] = true
			}
		}
		out = append(out, l)
	}
	return strings.Join(out, "\n"), finished, repeats
}

func runBacklogDedupe(args []string) int {
	fs := flag.NewFlagSet("backlog dedupe", flag.ContinueOnError)
	dryRun := fs.Bool("dry-run", false, "count what would move without writing")
	if err := fs.Parse(args); err != nil {
		return 1
	}
	cfg, err := config.Resolve()
	if err != nil {
		fmt.Fprintf(os.Stderr, "config: %v\n", err)
		return 1
	}
	path := fp.Join(cfg.EmilyRoot, "BACKLOG.md")
	raw, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintf(os.Stderr, "read BACKLOG.md: %v\n", err)
		return 3
	}
	kept, finished, repeats := dedupeBacklog(string(raw))
	fmt.Printf("  %d open items already marked done elsewhere, %d repeats of another open item\n", len(finished), len(repeats))
	if *dryRun || len(finished)+len(repeats) == 0 {
		return 0
	}
	now := time.Now().UTC()
	archive := fp.Join(cfg.EmilyRoot, "docs", "archive", "backlog-repeats-"+now.Format("2006-01-02")+".md")
	if err := os.MkdirAll(fp.Dir(archive), 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 3
	}
	var b strings.Builder
	if _, err := os.Stat(archive); os.IsNotExist(err) {
		b.WriteString("# Backlog repeats moved out by `emily backlog dedupe`\n\nEach line below repeats an item still in BACKLOG.md, matched by observation timestamp and opening words.\n")
	}
	fmt.Fprintf(&b, "\n## Already marked done elsewhere (%d)\n\n%s\n", len(finished), strings.Join(finished, "\n"))
	fmt.Fprintf(&b, "\n## Repeats of another open item (%d)\n\n%s\n", len(repeats), strings.Join(repeats, "\n"))
	f, err := os.OpenFile(archive, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		fmt.Fprintf(os.Stderr, "%v\n", err)
		return 3
	}
	_, werr := f.WriteString(b.String())
	if cerr := f.Close(); werr != nil || cerr != nil {
		fmt.Fprintf(os.Stderr, "write archive: %v %v (BACKLOG.md left unchanged)\n", werr, cerr)
		return 3
	}
	if err := os.WriteFile(path, []byte(kept), 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "write BACKLOG.md: %v\n", err)
		return 3
	}
	fmt.Printf("  moved to %s\n", archive)
	return 0
}
