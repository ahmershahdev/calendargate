package schedule

import (
	"testing"
	"time"
)

func TestReason(t *testing.T) {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	rule := Rule{
		Location: ny,
		Hours:    &Hours{Days: []string{"Monday", "Tuesday", "Friday"}, Start: "22:00", End: "06:00"},
		Frozen:   []string{"2026-11-07", "2026-11-08"},
		Allowed:  []string{"2026-11-08"},
	}
	for _, tt := range []struct {
		name, at, reason string
	}{
		{"before start", "2026-11-03T02:59:59Z", "outside configured business hours"},
		{"inclusive start", "2026-11-03T03:00:00Z", ""},
		{"overnight spill", "2026-11-03T10:59:00Z", ""},
		{"exclusive end", "2026-11-03T11:00:00Z", "outside configured business hours"},
		{"local freeze date", "2026-11-07T05:00:00Z", "a configured freeze date"},
		{"override", "2026-11-08T19:00:00Z", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := rule.Reason(instant(t, tt.at)); got != tt.reason {
				t.Fatalf("reason = %q, want %q", got, tt.reason)
			}
		})
	}
}

func TestDSTWindow(t *testing.T) {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct{ name, from, to, at, start, end string }{
		{"spring gap", "02:30", "04:00", "2026-03-08T06:59:00Z", "", "2026-03-08T07:00:00Z"},
		{"fall fold", "01:30", "02:30", "2026-11-01T05:45:00Z", "2026-11-01T06:00:00Z", "2026-11-01T06:30:00Z"},
		{"fall repeated start", "01:30", "02:30", "2026-11-01T06:20:00Z", "", "2026-11-01T06:30:00Z"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rule := Rule{Location: ny, Hours: &Hours{Days: []string{"Sunday"}, Start: tt.from, End: tt.to}}
			start, end := rule.Window(instant(t, tt.at))
			if !start.Equal(instant(t, tt.start)) || !end.Equal(instant(t, tt.end)) {
				t.Fatalf("window = %v to %v, want %s to %s", start, end, tt.start, tt.end)
			}
		})
	}
}

func TestMidnightFold(t *testing.T) {
	loc, err := time.LoadLocation("America/Goose_Bay")
	if err != nil {
		t.Fatal(err)
	}
	rule := Rule{Location: loc, Frozen: []string{"2009-10-31"}}
	start, end := rule.Window(instant(t, "2009-11-01T03:00:30Z"))
	if !start.Equal(instant(t, "2009-11-01T03:01:00Z")) || !end.Equal(instant(t, "2009-11-01T04:00:00Z")) {
		t.Fatalf("unexpected midnight fold window: %s to %s", start, end)
	}
}

func instant(t *testing.T, input string) time.Time {
	t.Helper()
	if input == "" {
		return time.Time{}
	}
	parsed, err := time.Parse(time.RFC3339, input)
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}
