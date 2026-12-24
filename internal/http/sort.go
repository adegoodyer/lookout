package http

import (
	"cmp"
	"net/url"
	"slices"
	"strings"
)

// column is one heading of the overview: how the table is sorted by it now, and where a click on it leads.
type column struct {
	Label string
	Key   string // "" when it can't be sorted
	Dir   string // ascending or descending when the table is sorted by it, as aria-sort says it
	URL   string // sorts by it; when it is sorted already, the other way round
	Hint  string // what that click does
}

type sorting struct {
	key, label string
	desc       bool      // the direction the first click gives
	says       [2]string // ascending, descending
}

var sortings = []sorting{
	{"name", "Project", false, [2]string{"A to Z", "Z to A"}},
	{"status", "Status", false, [2]string{"earliest first", "latest first"}},
	{"", "Phase", false, [2]string{}},
	{"steps", "Steps", true, [2]string{"least done first", "most done first"}},
	{"acceptance", "Acceptance", true, [2]string{"least done first", "most done first"}},
	{"decisions", "Decisions", true, [2]string{"fewest first", "most first"}},
	{"questions", "Questions", true, [2]string{"fewest first", "most first"}},
	{"checks", "Checks", true, [2]string{"fewest first", "most first"}},
	{"changed", "Last change", true, [2]string{"oldest first", "newest first"}},
}

// parseSort reads ?sort=steps or ?sort=-steps; anything unknown is by name.
func parseSort(q string) (key string, desc bool) {
	key, desc = strings.CutPrefix(q, "-")
	if key == "progress" { // what steps was called up to v0.3
		key = "steps"
	}
	for _, s := range sortings {
		if s.key != "" && s.key == key {
			return key, desc
		}
	}
	return "name", false
}

func sortParam(key string, desc bool) string {
	switch {
	case desc:
		return "-" + key
	case key == "name":
		return ""
	}
	return key
}

func columns(key string, desc bool, repo, status string) []column {
	out := make([]column, 0, len(sortings))
	for _, s := range sortings {
		c := column{Label: s.label, Key: s.key}
		if s.key != "" {
			next := s.desc
			if s.key == key {
				next = !desc
				c.Dir = "ascending"
				if desc {
					c.Dir = "descending"
				}
			}
			v := url.Values{}
			for k, x := range map[string]string{"repo": repo, "status": status, "sort": sortParam(s.key, next)} {
				if x != "" {
					v.Set(k, x)
				}
			}
			c.URL = "/"
			if len(v) > 0 {
				c.URL += "?" + v.Encode()
			}
			c.Hint = "Sort by " + strings.ToLower(s.label) + ", " + s.says[0]
			if next {
				c.Hint = "Sort by " + strings.ToLower(s.label) + ", " + s.says[1]
			}
		}
		out = append(out, c)
	}
	return out
}

// sortRows sorts by one column, then by name. A project with nothing in that column is last whichever way it goes.
func (s *Server) sortRows(rows []row, key string, desc bool) {
	value := func(r row) (float64, bool) {
		switch key {
		case "status":
			i := slices.Index(s.opts.Statuses, r.S.Status)
			return float64(i), i >= 0
		case "steps":
			return share(r.S.StepsDone, r.S.StepsTotal)
		case "acceptance":
			return share(r.S.UATDone, r.S.UATTotal)
		case "decisions":
			n := r.Decisions()
			return float64(n), n > 0
		case "questions":
			return float64(r.S.QuestionsOpen), r.S.QuestionsOpen > 0
		case "changed":
			at := r.P.Modified()
			return float64(at.Unix()), !at.IsZero()
		case "checks":
			return float64(r.S.Warnings*10000 + r.S.Infos), r.S.Warnings+r.S.Infos > 0 // a warning outweighs any notes
		}
		return 0, true
	}
	slices.SortStableFunc(rows, func(a, b row) int {
		name := cmp.Or(cmp.Compare(strings.ToLower(a.P.Name), strings.ToLower(b.P.Name)), cmp.Compare(a.P.Repo, b.P.Repo))
		if key == "name" {
			if desc {
				return -name
			}
			return name
		}
		x, okA := value(a)
		y, okB := value(b)
		if okA != okB {
			if okA {
				return -1
			}
			return 1
		}
		by := cmp.Compare(x, y)
		if desc {
			by = -by
		}
		return cmp.Or(by, name)
	})
}

func share(done, total int) (float64, bool) {
	if total == 0 {
		return 0, false
	}
	return float64(done) / float64(total), true
}

// Decisions is how many decision records a project has, whatever their status.
func (r row) Decisions() int { return r.S.ADRAccepted + r.S.ADRProposed + r.S.ADROther }
