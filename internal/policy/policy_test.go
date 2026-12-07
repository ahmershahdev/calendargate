package policy

import (
	"context"
	"errors"
	"testing"
	"time"

	v1 "github.com/ahmershahdev/calendargate/api/v1alpha1"
)

type memoryCalendar map[string][]string

func (c memoryCalendar) Dates(_ context.Context, calendar v1.Calendar, _ int) ([]string, error) {
	dates, ok := c[calendar.Country+calendar.Market]
	if !ok {
		return nil, errors.New("calendar unavailable")
	}
	return dates, nil
}

func TestCalendarUnionAndOverride(t *testing.T) {
	evaluator := Evaluator{Source: memoryCalendar{"PK": {"2026-12-25"}, "XNYS": {"2026-12-24"}}}
	spec := v1.ChangeFreezeSpec{
		Calendars:    []v1.Calendar{{Country: "PK"}, {Market: "XNYS"}},
		AllowedDates: []v1.Date{"2026-12-25"},
	}
	for _, tt := range []struct {
		day    int
		active bool
	}{{23, false}, {24, true}, {25, false}} {
		at := time.Date(2026, 12, tt.day, 12, 0, 0, 0, time.UTC)
		rule, err := evaluator.Rule(context.Background(), spec, at, false)
		if err != nil || (rule.Reason(at) != "") != tt.active {
			t.Fatalf("%v: active = %v, err = %v", at, rule.Reason(at) != "", err)
		}
	}
}
