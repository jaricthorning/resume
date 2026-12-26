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
	titles := []string{}
	for _, s := range r.Sections {
		titles = append(titles, s.Title)
	}
	if got := strings.Join(titles, "|"); got != "Experience|Education|Technical Capabilities|Papers|Projects" {
		t.Fatalf("sections %s", got)
	}
	exp := r.Sections[0]
	if len(exp.Entries) != 4 || string(exp.Entries[0].Title) != "DroneShield" || exp.Entries[0].Aside != "Sydney, Australia" {
		t.Fatalf("experience entries: %+v", exp.Entries)
	}
	ds := exp.Entries[0]
	if len(ds.Roles) != 3 || ds.Roles[0].Title != "Senior Software Engineer" || len(ds.Roles[0].Items) != 2 {
		t.Fatalf("droneshield roles: %+v", ds.Roles)
	}
	if !strings.Contains(string(exp.Entries[1].Roles[2].Items[0]), "20%") {
		t.Errorf("percent: %s", exp.Entries[1].Roles[2].Items[0])
	}
	if n := len(r.Sections[2].Skills); n != 8 || r.Sections[2].Skills[0].Label != "Languages" {
		t.Errorf("skills: %+v", r.Sections[2].Skills)
	}
	paper := r.Sections[3].Entries[0]
	if !strings.Contains(string(paper.Title), `href="https://ieeexplore.ieee.org/document/10376041"`) || paper.Aside != "Oct 2023" {
		t.Errorf("paper: %+v", paper)
	}
	if len(r.Sections[4].Entries) != 2 || len(r.Sections[4].Entries[0].Items) != 3 {
		t.Errorf("projects: %+v", r.Sections[4].Entries)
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
