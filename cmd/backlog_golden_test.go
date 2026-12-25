package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const sampleBacklog = `# B

## SECTION 1: FOUNDATION (current sprint)

- [ ] **VULTR-01 — move** off GCP
  - [ ] M2M agents
  - [x] boxes live

- [x] old done thing
  with a note under it

## INTAKE QUEUE (curated)

- [ ] **Do the thing** — obs ` + "`2026-08-01T00:00:00Z`" + `. CURATED: 2026-08-02.
- [ ] **Do the thing** — obs ` + "`2026-08-01T00:00:00Z`" + `. CURATED: 2026-09-24.
- [ ] **Other thing** — obs ` + "`2026-08-01T00:00:00Z`" + `. CURATED: 2026-09-24.
- [ ] **Finished thing** — obs ` + "`2026-08-03T00:00:00Z`" + `. CURATED: 2026-09-24.
- [ ] **Has notes** — obs ` + "`2026-08-04T00:00:00Z`" + `. CURATED: 2026-08-05.
- [ ] **Has notes** — obs ` + "`2026-08-04T00:00:00Z`" + `. CURATED: 2026-09-24.
  extra note

## SECTION 40: LATER, AFTER THE INTAKE QUEUE

- [x] **Finished thing** — obs ` + "`2026-08-03T00:00:00Z`" + `. Done.
- [ ] colon-section item

## SECTION 663 — Founder real-time: the shelved mode

- [ ] APOC-NET: network play

## SECTION 672 -- Founder real-time: the guns

On hold with it: APOC-NET (663). More text.

- [ ] GUN-A: newest item
- [ ] GUN-HANDS: founder play-test.
`

func TestExtractSections_afterIntakeAndDashHeaders(t *testing.T) {
	var nums []int
	for _, s := range extractSections(sampleBacklog) {
		nums = append(nums, sectionNum(s.header))
	}
	if fmt.Sprint(nums) != "[1 40 663 672]" {
		t.Fatalf("sections = %v", nums)
	}
}

func TestBuildGolden(t *testing.T) {
	g, open, intake := buildGolden(sampleBacklog, time.Date(2026, 12, 25, 0, 0, 0, 0, time.UTC))
	if open != 12 || intake != 6 {
		t.Errorf("open=%d intake=%d", open, intake)
	}
	newest, older := strings.Index(g, "GUN-A"), strings.Index(g, "colon-section item")
	if newest < 0 || older < 0 || newest > older {
		t.Errorf("newest direction must come first:\n%s", g)
	}
	if strings.Contains(g, "APOC-NET") {
		t.Error("an item on hold is shown as open work")
	}
	if i := strings.Index(g, "WAITING ON THE FOUNDER"); i < 0 || !strings.Contains(g[i:], "GUN-HANDS") {
		t.Errorf("play-test item not listed as waiting on the founder:\n%s", g)
	}
}

func TestBuildGolden_staysInBudget(t *testing.T) {
	var b strings.Builder
	for i := 1; i < 700; i++ {
		fmt.Fprintf(&b, "## SECTION %d — NAME %d\n\n", i, i)
		for j := 0; j < 8; j++ {
			fmt.Fprintf(&b, "- [ ] ITEM-%d-%d: %s\n", i, j, strings.Repeat("words ", 60))
		}
	}
	g, _, _ := buildGolden(b.String(), time.Now())
	if len(g) > goldenMaxBytes || !strings.Contains(g, "SECTION 699") || !strings.Contains(g, "## RULES") {
		t.Errorf("len=%d (max %d)", len(g), goldenMaxBytes)
	}
}

func TestBuildGolden_kanbanBucketIsNotNewest(t *testing.T) {
	g, _, _ := buildGolden("## SECTION 9000: ADDED VIA KANBAN\n\n- [ ] CARD-1: test card\n\n## SECTION 5 — REAL\n\n- [ ] REAL-1: work. session: claude-x\n", time.Now())
	if strings.Contains(g, "CARD-1") || !strings.Contains(g, "REAL-1: work.\n") {
		t.Errorf("got:\n%s", g)
	}
}

func TestDedupeBacklog(t *testing.T) {
	kept, finished, repeats := dedupeBacklog(sampleBacklog)
	if len(finished) != 1 || !strings.Contains(finished[0], "Finished thing") {
		t.Errorf("finished = %q", finished)
	}
	if len(repeats) != 1 || !strings.Contains(repeats[0], "Do the thing") {
		t.Errorf("repeats = %q", repeats)
	}
	// Same timestamp but different words stays; an item with notes under it stays.
	if !strings.Contains(kept, "Other thing") || strings.Count(kept, "Has notes") != 2 {
		t.Error("dedupe moved an item that is not a bare repeat")
	}
	if len(strings.Split(kept, "\n"))+2 != len(strings.Split(sampleBacklog, "\n")) {
		t.Error("lines lost")
	}
}

func TestArchive_losesNothing(t *testing.T) {
	root := t.TempDir()
	t.Setenv("EMILY_ROOT", root)
	path := filepath.Join(root, "BACKLOG.md")
	if err := os.WriteFile(path, []byte(sampleBacklog), 0o644); err != nil {
		t.Fatal(err)
	}
	if rc := runBacklogArchive([]string{"-no-commit"}); rc != 0 {
		t.Fatalf("rc=%d", rc)
	}
	after, _ := os.ReadFile(path)
	done, _ := os.ReadFile(filepath.Join(root, "DONE.md"))
	for _, l := range strings.Split(sampleBacklog, "\n") {
		if l != "" && !strings.Contains(string(after), l) && !strings.Contains(string(done), l) {
			t.Errorf("line lost by archive: %q", l)
		}
	}
}

func TestKnownObsKeys_guardsAgainstLostState(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "BACKLOG.md"), []byte(sampleBacklog), 0o644); err != nil {
		t.Fatal(err)
	}
	again := "- [ ] **Finished thing** — obs `2026-08-03T00:00:00Z`. CURATED: 2026-12-25."
	if !knownObsKeys(root)[obsKey(again)] {
		t.Error("a finished observation would be curated again")
	}
}
