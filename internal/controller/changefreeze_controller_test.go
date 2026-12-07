package controller

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	v1 "github.com/ahmershahdev/calendargate/api/v1alpha1"
	"github.com/ahmershahdev/calendargate/internal/policy"
	apps "k8s.io/api/apps/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func TestOverlappingScalePolicies(t *testing.T) {
	ctx := t.Context()
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	workload := &apps.Deployment{
		ObjectMeta: metav1.ObjectMeta{Name: "jobs", Namespace: "production"},
		Spec:       apps.DeploymentSpec{Replicas: ptr.To(int32(4))},
	}
	first := &v1.ChangeFreeze{ObjectMeta: metav1.ObjectMeta{Name: "first"}, Spec: v1.ChangeFreezeSpec{
		Action: v1.ScaleDown, ExtraDates: []v1.Date{"2026-12-24"},
		Selector: &v1.Selector{Namespaces: []string{"production"}},
	}}
	second := first.DeepCopy()
	second.Name = "second"
	r := newTestReconciler(t, workload, first, second)
	api := r.Client
	check := func(replicas int32, saved string) {
		t.Helper()
		if _, err := r.Reconcile(ctx, now); err != nil {
			t.Fatal(err)
		}
		if err := api.Get(ctx, client.ObjectKeyFromObject(workload), workload); err != nil {
			t.Fatal(err)
		}
		if *workload.Spec.Replicas != replicas || workload.Annotations[SavedReplicas] != saved {
			t.Fatalf("replicas=%d saved=%q, want %d and %q", *workload.Spec.Replicas, workload.Annotations[SavedReplicas], replicas, saved)
		}
	}
	check(0, "4")
	if err := api.Delete(ctx, first); err != nil {
		t.Fatal(err)
	}
	check(0, "4")
	if err := api.Delete(ctx, second); err != nil {
		t.Fatal(err)
	}
	check(4, "")
}

func TestReconcileReportsFreezeStatus(t *testing.T) {
	ctx := t.Context()
	start := time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC)
	end := start.Add(24 * time.Hour)
	freeze := &v1.ChangeFreeze{
		ObjectMeta: metav1.ObjectMeta{Name: "winter", Generation: 7},
		Spec:       v1.ChangeFreezeSpec{ExtraDates: []v1.Date{"2026-12-24"}, Action: v1.Block},
		Status:     v1.ChangeFreezeStatus{BlockedChanges: 3},
	}
	r := newTestReconciler(t, freeze)
	key := client.ObjectKeyFromObject(freeze)
	steps := []struct {
		name      string
		now       time.Time
		active    bool
		condition metav1.ConditionStatus
		reason    string
		start     *metav1.Time
		end       *metav1.Time
	}{
		{"before freeze", start.Add(-time.Hour), false, metav1.ConditionFalse, "WindowOpen", ptr.To(metav1.NewTime(start)), ptr.To(metav1.NewTime(end))},
		{"during freeze", start.Add(time.Hour), true, metav1.ConditionTrue, "WindowFrozen", nil, ptr.To(metav1.NewTime(end))},
		{"after freeze", end, false, metav1.ConditionFalse, "WindowOpen", nil, nil},
	}
	for _, step := range steps {
		t.Run(step.name, func(t *testing.T) {
			if _, err := r.Reconcile(ctx, step.now); err != nil {
				t.Fatal(err)
			}
			var got v1.ChangeFreeze
			if err := r.Client.Get(ctx, key, &got); err != nil {
				t.Fatal(err)
			}
			if got.Status.Active != step.active || got.Status.BlockedChanges != 3 {
				t.Fatalf("active=%t blockedChanges=%d, want %t and 3", got.Status.Active, got.Status.BlockedChanges, step.active)
			}
			if !got.Status.NextFreezeStart.Equal(step.start) || !got.Status.NextFreezeEnd.Equal(step.end) {
				t.Fatalf("forecast=(%v, %v), want (%v, %v)", got.Status.NextFreezeStart, got.Status.NextFreezeEnd, step.start, step.end)
			}
			checkCondition(t, &got, "Ready", metav1.ConditionTrue, "ScheduleResolved")
			checkCondition(t, &got, "Active", step.condition, step.reason)
		})
	}
}

func TestReconcileKeepsReplicasPausedWhileScheduleIsUnavailable(t *testing.T) {
	ctx := t.Context()
	frozen := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	workload := &apps.StatefulSet{
		ObjectMeta: metav1.ObjectMeta{Name: "queue", Namespace: "production"},
		Spec:       apps.StatefulSetSpec{Replicas: ptr.To(int32(3))},
	}
	freeze := &v1.ChangeFreeze{
		ObjectMeta: metav1.ObjectMeta{Name: "winter", Generation: 3},
		Spec: v1.ChangeFreezeSpec{
			Action:     v1.ScaleDown,
			Calendars:  []v1.Calendar{{Country: "PK"}},
			ExtraDates: []v1.Date{"2026-12-24"},
			Selector:   &v1.Selector{Namespaces: []string{"production"}},
		},
	}
	calendarUnavailable := errors.New("calendar temporarily unavailable")
	source := &testCalendarSource{err: calendarUnavailable}
	r := newTestReconciler(t, workload, freeze)
	r.Evaluator = policy.Evaluator{Source: source}
	steps := []struct {
		name         string
		now          time.Time
		calendarErr  error
		replicas     int32
		saved        string
		activeStatus metav1.ConditionStatus
		activeReason string
	}{
		{"known freeze with unavailable forecast", frozen, calendarUnavailable, 0, "3", metav1.ConditionTrue, "WindowFrozen"},
		{"current schedule unavailable", frozen.Add(24 * time.Hour), calendarUnavailable, 0, "3", metav1.ConditionUnknown, "ScheduleUnavailable"},
		{"calendar recovers", frozen.Add(24 * time.Hour), nil, 3, "", metav1.ConditionFalse, "WindowOpen"},
	}
	for _, step := range steps {
		t.Run(step.name, func(t *testing.T) {
			source.err = step.calendarErr
			if _, err := r.Reconcile(ctx, step.now); err != nil {
				t.Fatal(err)
			}
			var got apps.StatefulSet
			if err := r.Client.Get(ctx, client.ObjectKeyFromObject(workload), &got); err != nil {
				t.Fatal(err)
			}
			saved, hasSaved := got.Annotations[SavedReplicas]
			if !ptr.Equal(got.Spec.Replicas, ptr.To(step.replicas)) || saved != step.saved || hasSaved != (step.saved != "") {
				t.Fatalf("replicas=%v saved=%q (present: %t), want %d and %q", got.Spec.Replicas, saved, hasSaved, step.replicas, step.saved)
			}
			var status v1.ChangeFreeze
			if err := r.Client.Get(ctx, client.ObjectKeyFromObject(freeze), &status); err != nil {
				t.Fatal(err)
			}
			if status.Status.Active != (step.activeStatus == metav1.ConditionTrue) {
				t.Fatalf("active=%t, want condition %s", status.Status.Active, step.activeStatus)
			}
			checkCondition(t, &status, "Active", step.activeStatus, step.activeReason)
			if step.calendarErr == nil {
				checkCondition(t, &status, "Ready", metav1.ConditionTrue, "ScheduleResolved")
				return
			}
			ready := checkCondition(t, &status, "Ready", metav1.ConditionFalse, "ScheduleUnavailable")
			if ready.Message != step.calendarErr.Error() || status.Status.NextFreezeStart != nil || status.Status.NextFreezeEnd != nil {
				t.Fatalf("unexpected status for unavailable calendar: %+v", status.Status)
			}
		})
	}
}

func TestReconcileRejectsInvalidSavedReplicas(t *testing.T) {
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	for _, saved := range []string{"invalid", "0", "-1", "2147483648"} {
		t.Run(saved, func(t *testing.T) {
			ctx := t.Context()
			workload := &apps.Deployment{
				ObjectMeta: metav1.ObjectMeta{
					Name: "jobs", Namespace: "production", Annotations: map[string]string{SavedReplicas: saved},
				},
				Spec: apps.DeploymentSpec{Replicas: ptr.To(int32(0))},
			}
			r := newTestReconciler(t, workload)
			_, err := r.Reconcile(ctx, now)
			want := fmt.Sprintf("invalid saved replica count for production/jobs: %q", saved)
			if err == nil || err.Error() != want {
				t.Fatalf("reconcile error=%v, want %q", err, want)
			}
			var got apps.Deployment
			if err := r.Client.Get(ctx, client.ObjectKeyFromObject(workload), &got); err != nil {
				t.Fatal(err)
			}
			if !ptr.Equal(got.Spec.Replicas, ptr.To(int32(0))) || got.Annotations[SavedReplicas] != saved {
				t.Fatalf("invalid saved replica annotation or paused replica count changed: %+v", got)
			}
		})
	}
}

type testCalendarSource struct {
	err error
}

func (source *testCalendarSource) Dates(context.Context, v1.Calendar, int) ([]string, error) {
	return nil, source.err
}

func newTestReconciler(t *testing.T, objects ...client.Object) ChangeFreezeReconciler {
	t.Helper()
	scheme := runtime.NewScheme()
	for _, add := range []func(*runtime.Scheme) error{apps.AddToScheme, v1.AddToScheme} {
		if err := add(scheme); err != nil {
			t.Fatal(err)
		}
	}
	api := fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(&v1.ChangeFreeze{}).WithObjects(objects...).Build()
	return ChangeFreezeReconciler{Client: api, Reader: api, Interval: time.Second}
}

func checkCondition(t *testing.T, freeze *v1.ChangeFreeze, name string, status metav1.ConditionStatus, reason string) metav1.Condition {
	t.Helper()
	condition := meta.FindStatusCondition(freeze.Status.Conditions, name)
	if condition == nil || condition.Status != status || condition.Reason != reason || condition.ObservedGeneration != freeze.Generation {
		t.Fatalf("condition %s=%+v, want status %s, reason %s, generation %d", name, condition, status, reason, freeze.Generation)
	}
	return *condition
}
