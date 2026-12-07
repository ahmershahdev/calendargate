package policy

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	v1 "github.com/ahmershahdev/calendargate/api/v1alpha1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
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

func TestRuleRejectsInvalidConfiguration(t *testing.T) {
	at := time.Date(2026, 12, 29, 8, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name string
		spec v1.ChangeFreezeSpec
		want string
	}{
		{"machine time zone", v1.ChangeFreezeSpec{BusinessHours: &v1.BusinessHours{TimeZone: "Local"}}, "named time zone"},
		{"unknown time zone", v1.ChangeFreezeSpec{BusinessHours: &v1.BusinessHours{TimeZone: "Invalid/Zone"}}, "load business hours time zone"},
		{"invalid freeze date", v1.ChangeFreezeSpec{ExtraDates: []v1.Date{"2026-02-30"}}, "2026-02-30"},
		{"invalid allowed date", v1.ChangeFreezeSpec{AllowedDates: []v1.Date{"2026-02-30"}}, "2026-02-30"},
		{"missing calendar source", v1.ChangeFreezeSpec{Calendars: []v1.Calendar{{Country: "PK"}}}, "HolidayOps is not configured"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := (Evaluator{}).Rule(t.Context(), tc.spec, at, false)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Rule() error = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestRuleUsesExplicitDatesWithoutCalendarSource(t *testing.T) {
	at := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	rule, err := (Evaluator{}).Rule(t.Context(), v1.ChangeFreezeSpec{
		ExtraDates: []v1.Date{"2026-12-30"},
	}, at, false)
	if err != nil || rule.Reason(at) == "" || rule.Reason(at.AddDate(0, 0, 1)) != "" {
		t.Fatalf("explicit date reason = %q, next date reason = %q, error = %v",
			rule.Reason(at), rule.Reason(at.AddDate(0, 0, 1)), err)
	}
}

type calendarRequestLog struct {
	years []int
	err   error
}

func (c *calendarRequestLog) Dates(_ context.Context, _ v1.Calendar, year int) ([]string, error) {
	c.years = append(c.years, year)
	return nil, c.err
}

func TestRuleSkipsCalendarLookupWhenAlreadyFrozen(t *testing.T) {
	at := time.Date(2026, 12, 29, 8, 0, 0, 0, time.UTC)
	source := &calendarRequestLog{}
	spec := v1.ChangeFreezeSpec{
		Calendars: []v1.Calendar{{Country: "PK"}},
		BusinessHours: &v1.BusinessHours{
			Days: []v1.Weekday{"Tuesday"}, Start: "09:00", End: "17:00", TimeZone: "UTC",
		},
	}
	evaluator := Evaluator{Source: source}
	rule, err := evaluator.Rule(t.Context(), spec, at, false)
	if err != nil || rule.Reason(at) == "" || len(source.years) != 0 {
		t.Fatalf("blocked by hours = %q, calendar requests = %v, error = %v", rule.Reason(at), source.years, err)
	}

	if _, err = evaluator.Rule(t.Context(), spec, at, true); err != nil || !slices.Equal(source.years, []int{2026, 2027}) {
		t.Fatalf("forecast calendar requests = %v, error = %v", source.years, err)
	}

	unavailable := errors.New("calendar is unavailable")
	source.err = unavailable
	if _, err = evaluator.Rule(t.Context(), spec, at.Add(2*time.Hour), false); !errors.Is(err, unavailable) {
		t.Fatalf("Rule() error = %v, want %v", err, unavailable)
	}
}

func TestMatchesWorkload(t *testing.T) {
	protected := &metav1.LabelSelector{MatchLabels: map[string]string{"release-tier": "protected"}}
	invalid := &metav1.LabelSelector{MatchExpressions: []metav1.LabelSelectorRequirement{
		{Key: "release-tier", Operator: "Invalid"},
	}}
	for _, tc := range []struct {
		name     string
		selector *v1.Selector
		want     bool
		wantErr  bool
	}{
		{name: "all workloads", want: true},
		{name: "another namespace", selector: &v1.Selector{Namespaces: []string{"staging"}}},
		{name: "matching namespace", selector: &v1.Selector{Namespaces: []string{"production"}}, want: true},
		{name: "matching label", selector: &v1.Selector{LabelSelector: protected}, want: true},
		{name: "another label", selector: &v1.Selector{LabelSelector: &metav1.LabelSelector{
			MatchLabels: map[string]string{"release-tier": "standard"},
		}}},
		{name: "invalid selector", selector: &v1.Selector{LabelSelector: invalid}, wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Matches(v1.ChangeFreezeSpec{Selector: tc.selector}, "production", map[string]string{"release-tier": "protected"})
			if got != tc.want || (err != nil) != tc.wantErr {
				t.Fatalf("Matches() = %v, %v, want match %v, error %v", got, err, tc.want, tc.wantErr)
			}
		})
	}
}
