package texresume

import (
	"errors"
	"html/template"
	"regexp"
	"strings"
)

// Resume is the structured content of one .tex resume.
type Resume struct {
	Name     string    `json:"name"`
	LinkedIn string    `json:"linkedin,omitempty"` // e.g. linkedin.com/in/x
	GitHub   string    `json:"github,omitempty"`   // e.g. github.com/x
	Email    string    `json:"email,omitempty"`    // empty when the .tex holds a placeholder
	Sections []Section `json:"sections"`
}

// Section is one \section{...}.
type Section struct {
	Title   string  `json:"title"`
	Entries []Entry `json:"entries,omitempty"`
	Skills  []Skill `json:"skills,omitempty"`
}

// Entry is an organisation (\resumeSubheading) or a project/paper
// (\resumeProjectHeading).
type Entry struct {
	Title template.HTML   `json:"title"`
	Aside string          `json:"aside,omitempty"` // location or date, right-aligned in the PDF
	Roles []Role          `json:"roles,omitempty"`
	Items []template.HTML `json:"items,omitempty"`
}

// Role is a \resumeSubSubheading under an organisation.
type Role struct {
	Title string          `json:"title"`
	Dates string          `json:"dates,omitempty"`
	Items []template.HTML `json:"items,omitempty"`
}

// Skill is a "\textbf{Label}{: values}" row.
type Skill struct {
	Label  string `json:"label"`
	Values string `json:"values"`
}

var defRe = regexp.MustCompile(`\\def\\([A-Za-z]+)\{([^}]*)\}`)

// dash turns a plain " - " range (Jul 2025 - Dec 2026) into an en dash.
func dash(s string) string { return strings.ReplaceAll(s, " - ", " – ") }

// placeholder contact details in the public repo are left off the site.
func isPlaceholder(v string) bool {
	v = strings.ToLower(strings.TrimSpace(v))
	return v == "" || strings.Contains(v, "example") || strings.Trim(v, "0 +") == ""
}

// Parse reads a jakegut-style resume.
func Parse(src string) (*Resume, error) {
	src = stripComments(src)
	defs := map[string]string{}
	for _, m := range defRe.FindAllStringSubmatch(src, -1) {
		defs[m[1]] = strings.TrimSpace(m[2])
	}
	begin := strings.Index(src, `\begin{document}`)
	end := strings.LastIndex(src, `\end{document}`)
	if begin < 0 || end < begin {
		return nil, errors.New("texresume: no document body")
	}
	body := src[begin+len(`\begin{document}`) : end]

	r := &Resume{
		Name:     ToText(defs["name"]),
		LinkedIn: defs["linkedIn"],
		GitHub:   defs["github"],
	}
	if e := defs["email"]; !isPlaceholder(e) {
		r.Email = e
	}

	sc := &scanner{s: body}
	var sec *Section
	var entry *Entry
	for !sc.eof() {
		if sc.s[sc.pos] != '\\' {
			sc.pos++
			continue
		}
		name, _ := sc.readCommand()
		switch name {
		case "section":
			t, _ := sc.readGroup()
			r.Sections = append(r.Sections, Section{Title: ToText(t)})
			sec = &r.Sections[len(r.Sections)-1]
			entry = nil
		case "resumeSubheading":
			a, _ := sc.readGroup()
			b, _ := sc.readGroup()
			if sec == nil {
				continue
			}
			sec.Entries = append(sec.Entries, Entry{Title: template.HTML(ToHTML(a)), Aside: dash(ToText(b))})
			entry = &sec.Entries[len(sec.Entries)-1]
		case "resumeProjectHeading":
			a, _ := sc.readGroup()
			b, _ := sc.readGroup()
			if sec == nil {
				continue
			}
			sec.Entries = append(sec.Entries, Entry{Title: template.HTML(ToHTML(a)), Aside: dash(ToText(b))})
			entry = &sec.Entries[len(sec.Entries)-1]
		case "resumeSubSubheading":
			a, _ := sc.readGroup()
			b, _ := sc.readGroup()
			if sec == nil {
				continue
			}
			if entry == nil {
				sec.Entries = append(sec.Entries, Entry{})
				entry = &sec.Entries[len(sec.Entries)-1]
			}
			entry.Roles = append(entry.Roles, Role{Title: ToText(a), Dates: dash(ToText(b))})
		case "resumeItem", "resumeSubItem":
			a, _ := sc.readGroup()
			if entry == nil {
				continue
			}
			item := template.HTML(ToHTML(a))
			if n := len(entry.Roles); n > 0 {
				entry.Roles[n-1].Items = append(entry.Roles[n-1].Items, item)
			} else {
				entry.Items = append(entry.Items, item)
			}
		case "textbf":
			// A skills row is \textbf{Label}{: values}.
			label, _ := sc.readGroup()
			if sec == nil || !sc.peekGroup() {
				continue
			}
			save := sc.pos
			vals, _ := sc.readGroup()
			if v := strings.TrimSpace(vals); strings.HasPrefix(v, ":") {
				sec.Skills = append(sec.Skills, Skill{
					Label:  ToText(label),
					Values: ToText(strings.TrimSpace(strings.TrimPrefix(v, ":"))),
				})
			} else {
				sc.pos = save
			}
		}
	}
	if r.Name == "" || len(r.Sections) == 0 {
		return nil, errors.New("texresume: no name or sections found")
	}
	return r, nil
}
