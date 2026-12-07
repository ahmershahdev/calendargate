// +kubebuilder:rbac:groups=calendargate.ahmershah.dev,resources=changefreezes,verbs=get;list
// +kubebuilder:rbac:groups=calendargate.ahmershah.dev,resources=changefreezes/status,verbs=get;patch;update
// +kubebuilder:rbac:groups=apps,resources=deployments;statefulsets,verbs=get;list;patch
// +kubebuilder:rbac:groups=events.k8s.io,resources=events,verbs=create;patch
package controller

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	v1 "github.com/ahmershahdev/calendargate/api/v1alpha1"
	"github.com/ahmershahdev/calendargate/internal/policy"
	"github.com/prometheus/client_golang/prometheus"
	apps "k8s.io/api/apps/v1"
	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/tools/events"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/metrics"
)

const SavedReplicas = "calendargate.ahmershah.dev/original-replicas"

var activePolicies = prometheus.NewGauge(prometheus.GaugeOpts{
	Name: "calendargate_active_freezes",
	Help: "Number of ChangeFreeze policies known to be active.",
})

func init() {
	metrics.Registry.MustRegister(activePolicies)
}

type ChangeFreezeReconciler struct {
	Client            client.Client
	Reader            client.Reader
	Evaluator         policy.Evaluator
	Recorder          events.EventRecorder
	OperatorNamespace string
	Interval          time.Duration
}

func (*ChangeFreezeReconciler) NeedLeaderElection() bool { return true }

func (r *ChangeFreezeReconciler) Start(ctx context.Context) error {
	for ctx.Err() == nil {
		runCtx, cancel := context.WithTimeout(ctx, r.Interval)
		delay, err := r.Reconcile(runCtx, time.Now())
		cancel()
		if err != nil {
			log.FromContext(ctx).Error(err, "reconcile ChangeFreeze policies")
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil
		case <-timer.C:
		}
	}
	return nil
}

func (r *ChangeFreezeReconciler) Reconcile(ctx context.Context, now time.Time) (time.Duration, error) {
	started := time.Now()
	var policies v1.ChangeFreezeList
	if err := r.Reader.List(ctx, &policies); err != nil {
		return r.Interval, err
	}
	type scalePolicy struct {
		spec    v1.ChangeFreezeSpec
		active  bool
		unknown bool
	}
	var scale []scalePolicy
	var issues []error
	delay := r.Interval
	activeCount := 0
	for _, freeze := range policies.Items {
		current, err := r.Evaluator.Rule(ctx, freeze.Spec, now, false)
		currentUnknown := err != nil
		active := err == nil && current.Reason(now) != ""
		if active {
			activeCount++
		}
		if freeze.Spec.Action == v1.ScaleDown {
			scale = append(scale, scalePolicy{freeze.Spec, active, err != nil})
		}
		status := freeze.DeepCopy()
		status.Status.Active = active
		status.Status.NextFreezeStart = nil
		status.Status.NextFreezeEnd = nil
		ready := metav1.Condition{Type: "Ready", Status: metav1.ConditionTrue, Reason: "ScheduleResolved", Message: "The schedule is ready", ObservedGeneration: freeze.Generation}
		if err == nil {
			var start, end time.Time
			forecast, forecastErr := r.Evaluator.Rule(ctx, freeze.Spec, now, true)
			if forecastErr == nil {
				start, end = forecast.Window(now)
				status.Status.NextFreezeStart = timestamp(start)
				status.Status.NextFreezeEnd = timestamp(end)
				for _, boundary := range []time.Time{start, end} {
					if boundary.After(now) {
						delay = min(delay, boundary.Sub(now))
					}
				}
			}
			err = forecastErr
		}
		if err != nil {
			ready.Status, ready.Reason, ready.Message = metav1.ConditionFalse, "ScheduleUnavailable", err.Error()
		}
		meta.SetStatusCondition(&status.Status.Conditions, ready)
		freezeCondition := metav1.Condition{Type: "Active", Status: metav1.ConditionFalse, Reason: "WindowOpen", Message: "The deployment window is open", ObservedGeneration: freeze.Generation}
		if active {
			freezeCondition.Status, freezeCondition.Reason, freezeCondition.Message = metav1.ConditionTrue, "WindowFrozen", current.Reason(now)
		} else if currentUnknown {
			freezeCondition.Status, freezeCondition.Reason, freezeCondition.Message = metav1.ConditionUnknown, "ScheduleUnavailable", "The deployment window could not be resolved"
		}
		meta.SetStatusCondition(&status.Status.Conditions, freezeCondition)
		if !equality.Semantic.DeepEqual(freeze.Status, status.Status) {
			if err := r.Client.Status().Patch(ctx, status, client.MergeFrom(&freeze)); err != nil {
				issues = append(issues, client.IgnoreNotFound(err))
			}
		}
	}
	activePolicies.Set(float64(activeCount))
	action := func(obj client.Object) (bool, bool, error) {
		var hold, unknown bool
		namespace := obj.GetNamespace()
		if namespace == r.OperatorNamespace || slices.Contains([]string{"kube-system", "kube-public", "kube-node-lease"}, namespace) {
			return false, false, nil
		}
		for _, freeze := range scale {
			if !freeze.active && !freeze.unknown {
				continue
			}
			matches, err := policy.Matches(freeze.spec, namespace, obj.GetLabels())
			if err != nil {
				return false, true, err
			}
			hold = hold || (matches && freeze.active)
			unknown = unknown || (matches && freeze.unknown)
		}
		return hold, unknown, nil
	}
	var deployments apps.DeploymentList
	if err := r.Reader.List(ctx, &deployments); err != nil {
		issues = append(issues, err)
	}
	for i := range deployments.Items {
		obj := &deployments.Items[i]
		issues = append(issues, r.scale(ctx, obj, &obj.Spec.Replicas, action))
	}
	var sets apps.StatefulSetList
	if err := r.Reader.List(ctx, &sets); err != nil {
		issues = append(issues, err)
	}
	for i := range sets.Items {
		obj := &sets.Items[i]
		issues = append(issues, r.scale(ctx, obj, &obj.Spec.Replicas, action))
	}
	return max(time.Second, delay-time.Since(started)), errors.Join(issues...)
}

func (r *ChangeFreezeReconciler) scale(ctx context.Context, obj client.Object, replicas **int32, action func(client.Object) (bool, bool, error)) error {
	hold, unknown, err := action(obj)
	if err != nil {
		return err
	}
	annotations := obj.GetAnnotations()
	value, saved := annotations[SavedReplicas]
	current := ptr.Deref(*replicas, 1)
	if (hold && current == 0) || (!hold && (!saved || unknown)) {
		return nil
	}
	before := obj.DeepCopyObject().(client.Object)
	reason, message := "WorkloadScaledDown", "Paused replicas during an active ChangeFreeze"
	if hold {
		if !saved {
			if annotations == nil {
				annotations = make(map[string]string)
			}
			annotations[SavedReplicas] = strconv.Itoa(int(current))
		}
		*replicas = ptr.To(int32(0))
	} else {
		previous, err := strconv.ParseInt(value, 10, 32)
		if err != nil || previous < 1 {
			return fmt.Errorf("invalid saved replica count for %s/%s: %q", obj.GetNamespace(), obj.GetName(), value)
		}
		delete(annotations, SavedReplicas)
		*replicas = ptr.To(int32(previous))
		reason, message = "WorkloadRestored", "Restored replicas after the ChangeFreeze"
	}
	obj.SetAnnotations(annotations)
	patch := client.MergeFromWithOptions(before, client.MergeFromWithOptimisticLock{})
	if err := r.Client.Patch(ctx, obj, patch); err != nil {
		return client.IgnoreNotFound(err)
	}
	if r.Recorder != nil {
		r.Recorder.Eventf(obj, nil, core.EventTypeNormal, reason, "ReconcileScale", "%s", message)
	}
	return nil
}

func timestamp(t time.Time) *metav1.Time {
	if t.IsZero() {
		return nil
	}
	return ptr.To(metav1.NewTime(t.UTC()))
}
