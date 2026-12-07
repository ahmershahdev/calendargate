package schedule

import (
	"fmt"
	"slices"
	"time"
	_ "time/tzdata"
)

type Hours struct {
	Days  []string
	Start string
	End   string
}

type Rule struct {
	Location *time.Location
	Hours    *Hours
	Frozen   []string
	Allowed  []string
}

func (r Rule) Reason(at time.Time) string {
	local := at.In(r.Location)
	date := local.Format(time.DateOnly)
	switch {
	case slices.Contains(r.Allowed, date):
		return ""
	case slices.Contains(r.Frozen, date):
		return "a configured freeze date"
	case r.Hours == nil:
		return ""
	}
	clock := local.Format("15:04")
	day := local.Weekday().String()
	h := r.Hours
	if h.Start < h.End {
		if slices.Contains(h.Days, day) && clock >= h.Start && clock < h.End {
			return ""
		}
	} else if clock >= h.Start && slices.Contains(h.Days, day) ||
		clock < h.End && slices.Contains(h.Days, local.AddDate(0, 0, -1).Weekday().String()) {
		return ""
	}
	return "outside configured business hours"
}

func (r Rule) Window(now time.Time) (start, end time.Time) {
	if len(r.Frozen) == 0 && r.Hours == nil {
		return start, end
	}
	local := now.In(r.Location)
	day := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.UTC)
	candidates := make([]time.Time, 0, 1104)
	// An offset change near midnight can briefly bring back the previous calendar date.
	for offset := -1; offset <= 366; offset++ {
		candidates = append(candidates, r.boundaries(day.AddDate(0, 0, offset))...)
	}
	slices.SortFunc(candidates, time.Time.Compare)
	active := r.Reason(now) != ""
	for _, candidate := range candidates {
		if !candidate.After(now) {
			continue
		}
		next := r.Reason(candidate) != ""
		switch {
		case active && !next:
			return start, candidate
		case !active && next:
			start, active = candidate, true
		}
	}
	return start, end
}

func (r Rule) boundaries(date time.Time) []time.Time {
	wallTimes := []time.Time{date}
	if r.Hours != nil {
		for _, clock := range []string{r.Hours.Start, r.Hours.End} {
			wall, _ := time.Parse("15:04", clock)
			wallTimes = append(wallTimes, date.Add(time.Duration(wall.Hour())*time.Hour+time.Duration(wall.Minute())*time.Minute))
		}
	}
	var candidates []time.Time
	limit := date.Add(48 * time.Hour)
	// Map wall times within each zone interval to preserve both occurrences of a repeated clock time.
	for probe := date.Add(-24 * time.Hour); probe.Before(limit); {
		local := probe.In(r.Location)
		_, offset := local.Zone()
		_, next := local.ZoneBounds()
		for _, wall := range wallTimes {
			actual := wall.Add(-time.Duration(offset) * time.Second)
			if !actual.Before(probe) && (next.IsZero() || actual.Before(next)) {
				candidates = append(candidates, actual)
			}
		}
		if next.IsZero() || !next.After(probe) || !next.Before(limit) {
			break
		}
		y, m, d := next.In(r.Location).Date()
		if date.Equal(time.Date(y, m, d, 0, 0, 0, 0, time.UTC)) {
			candidates = append(candidates, next)
		}
		probe = next
	}
	return candidates
}

func ValidateDate(date string) error {
	if _, err := time.Parse(time.DateOnly, date); err != nil {
		return fmt.Errorf("invalid date %q: expected YYYY-MM-DD", date)
	}
	return nil
}
