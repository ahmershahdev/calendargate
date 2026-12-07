package policy

import (
	"context"
	"fmt"
	"slices"
	"time"

	v1 "github.com/ahmershahdev/calendargate/api/v1alpha1"
	"github.com/ahmershahdev/calendargate/internal/schedule"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
)

type CalendarSource interface {
	Dates(context.Context, v1.Calendar, int) ([]string, error)
}

type Evaluator struct {
	Source CalendarSource
}

func (e Evaluator) Rule(ctx context.Context, spec v1.ChangeFreezeSpec, now time.Time, forecast bool) (schedule.Rule, error) {
	rule := schedule.Rule{Location: time.UTC}
	if h := spec.BusinessHours; h != nil {
		if h.TimeZone == "Local" {
			return rule, fmt.Errorf("business hours require a named time zone")
		}
		loc, err := time.LoadLocation(h.TimeZone)
		if err != nil {
			return rule, fmt.Errorf("load business hours time zone: %w", err)
		}
		rule.Location = loc
		rule.Hours = &schedule.Hours{Start: string(h.Start), End: string(h.End)}
		for _, day := range h.Days {
			rule.Hours.Days = append(rule.Hours.Days, string(day))
		}
	}
	for _, date := range spec.ExtraDates {
		if err := schedule.ValidateDate(string(date)); err != nil {
			return rule, err
		}
		rule.Frozen = append(rule.Frozen, string(date))
	}
	for _, date := range spec.AllowedDates {
		if err := schedule.ValidateDate(string(date)); err != nil {
			return rule, err
		}
		rule.Allowed = append(rule.Allowed, string(date))
	}
	if len(spec.Calendars) == 0 || (!forecast && (slices.Contains(rule.Allowed, now.In(rule.Location).Format(time.DateOnly)) || rule.Reason(now) != "")) {
		return rule, nil
	}
	if e.Source == nil {
		return rule, fmt.Errorf("HolidayOps is not configured")
	}
	local := now.In(rule.Location)
	lastYear := local.Year()
	if forecast {
		lastYear = local.AddDate(0, 0, 366).Year()
	}
	for _, calendar := range spec.Calendars {
		for year := local.Year(); year <= lastYear; year++ {
			dates, err := e.Source.Dates(ctx, calendar, year)
			if err != nil {
				return rule, err
			}
			rule.Frozen = append(rule.Frozen, dates...)
		}
	}
	return rule, nil
}

func Matches(spec v1.ChangeFreezeSpec, namespace string, workloadLabels map[string]string) (bool, error) {
	scope := spec.Selector
	if scope == nil {
		return true, nil
	}
	if len(scope.Namespaces) != 0 && !slices.Contains(scope.Namespaces, namespace) {
		return false, nil
	}
	if scope.LabelSelector == nil {
		return true, nil
	}
	selector, err := metav1.LabelSelectorAsSelector(scope.LabelSelector)
	if err != nil {
		return false, err
	}
	return selector.Matches(labels.Set(workloadLabels)), nil
}
