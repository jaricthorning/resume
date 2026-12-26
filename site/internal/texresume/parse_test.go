package texresume

import (
	"os"
	"strings"
	"testing"
)

func TestToHTML(t *testing.T) {
	cases := map[string]string{
		`cutting memory by 20\%.`: `cutting memory by 20%.`,
		`pp.~1--5`:                `pp.&nbsp;1&ndash;5`,
		`\textbf{LoRaWAN WSN} $|$ \emph{Python, C}`: `<strong>LoRaWAN WSN</strong> | <em>Python, C</em>`,
		`\href{https://x.org/a}{\underline{x.org}}`: `<a href="https://x.org/a" rel="noopener">x.org</a>`,
		`\href{javascript:alert(1)}{bad}`:           `bad`,
		`a <script> & b`:                            `a &lt;script&gt; &amp; b`,
		`Sub-1 GHz`:                                 `Sub-1 GHz`,
		`\small{\item{ text \vspace{-2pt}}}`:        `text`,
	}
	for in, want := range cases {
		if got := ToHTML(in); got != want {
			t.Errorf("ToHTML(%q) = %q, want %q", in, got, want)
		}
	}
}

func parseFile(t *testing.T, path string) *Resume {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Skipf("no %s: %v", path, err)
	}
	r, err := Parse(string(b))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestParseEnglish(t *testing.T) {
	r := parseFile(t, "../../../main.tex")
	if r.Name != "Jaric Thorning" {
		t.Errorf("name %q", r.Name)
	}
	if r.Email != "" {
		t.Errorf("placeholder email leaked: %q", r.Email)
	}
	sec := map[string]Section{}
	for _, s := range r.Sections {
		sec[s.Title] = s
	}
	// The resume's content changes over time, so check structure, not text.
	for _, want := range []string{"Experience", "Education", "Technical Capabilities", "Papers", "Projects"} {
		if _, ok := sec[want]; !ok {
			t.Fatalf("missing section %q", want)
		}
	}
	exp := sec["Experience"]
	if len(exp.Entries) < 2 || exp.Entries[0].Title == "" || exp.Entries[0].Aside == "" {
		t.Fatalf("experience entries: %+v", exp.Entries)
	}
	if ds := exp.Entries[0]; len(ds.Roles) == 0 || ds.Roles[0].Title == "" || len(ds.Roles[0].Items) == 0 {
		t.Fatalf("first employer roles: %+v", ds.Roles)
	}
	if !strings.Contains(string(exp.Entries[1].Roles[2].Items[0]), "20%") {
		t.Errorf("escaped percent not converted: %s", exp.Entries[1].Roles[2].Items[0])
	}
	if sk := sec["Technical Capabilities"].Skills; len(sk) == 0 || sk[0].Label == "" || sk[0].Values == "" {
		t.Errorf("skills: %+v", sk)
	}
	paper := sec["Papers"].Entries[0]
	if !strings.Contains(string(paper.Title), `href="https://ieeexplore.ieee.org/`) || paper.Aside == "" {
		t.Errorf("paper: %+v", paper)
	}
	if p := sec["Projects"].Entries; len(p) == 0 || len(p[0].Items) == 0 {
		t.Errorf("projects: %+v", p)
	}
}

func TestParseGerman(t *testing.T) {
	r := parseFile(t, "../../../main_de.tex")
	if r.Sections[0].Title != "Berufserfahrung" {
		t.Fatalf("first section %q", r.Sections[0].Title)
	}
	if got := r.Sections[0].Entries[0].Roles[0].Dates; got != "Dez. 2026 – heute" {
		t.Errorf("dates %q", got)
	}
	if !strings.Contains(r.Sections[2].Skills[7].Values, "Dämpfungsglied") {
		t.Errorf("umlauts: %q", r.Sections[2].Skills[7].Values)
	}
}
