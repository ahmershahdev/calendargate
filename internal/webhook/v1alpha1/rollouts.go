// +kubebuilder:webhook:path=/validate-workload-rollouts,mutating=false,failurePolicy=fail,sideEffects=NoneOnDryRun,groups=apps,resources=deployments;statefulsets;daemonsets,verbs=update,versions=v1,name=vworkloads-v1.calendargate.ahmershah.dev,admissionReviewVersions=v1,timeoutSeconds=8
package v1alpha1

import (
	"context"
	"fmt"
	"net/http"
	"time"

	v1 "github.com/ahmershahdev/calendargate/api/v1alpha1"
	"github.com/ahmershahdev/calendargate/internal/policy"
	"github.com/prometheus/client_golang/prometheus"
	admissionv1 "k8s.io/api/admission/v1"
	apps "k8s.io/api/apps/v1"
	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	"k8s.io/client-go/tools/events"
	"k8s.io/client-go/util/retry"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/metrics"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"
)

const RolloutPath = "/validate-workload-rollouts"

var blocked = prometheus.NewCounter(prometheus.CounterOpts{
	Name: "calendargate_blocked_rollouts_total",
	Help: "Number of rollout updates blocked by a ChangeFreeze.",
})

func init() {
	metrics.Registry.MustRegister(blocked)
}

type RolloutGuard struct {
	Reader    client.Reader
	Client    client.Client
	Decoder   admission.Decoder
	Evaluator policy.Evaluator
	Recorder  events.EventRecorder
	Now       func() time.Time
}

func (g *RolloutGuard) Handle(ctx context.Context, req admission.Request) admission.Response {
	if req.Operation != admissionv1.Update || req.SubResource != "" {
		return admission.Allowed("request does not change a workload rollout")
	}
	oldWorkload, oldTemplate, err := g.decode(req, true)
	if err != nil {
		return admission.Errored(http.StatusBadRequest, err)
	}
	newWorkload, newTemplate, err := g.decode(req, false)
	if err != nil {
		return admission.Errored(http.StatusBadRequest, err)
	}
	if oldTemplate == nil || equality.Semantic.DeepEqual(oldTemplate, newTemplate) {
		return admission.Allowed("pod template is unchanged")
	}
	ctx, cancel := context.WithTimeout(ctx, 7*time.Second)
	defer cancel()
	var policies v1.ChangeFreezeList
	if err := g.Reader.List(ctx, &policies); err != nil {
		return admission.Errored(http.StatusServiceUnavailable, fmt.Errorf("list ChangeFreeze policies: %w", err))
	}
	now := g.Now()
	var denied []v1.ChangeFreeze
	var message string
	for _, freeze := range policies.Items {
		oldMatches, err := policy.Matches(freeze.Spec, req.Namespace, oldWorkload.GetLabels())
		if err != nil {
			return admission.Denied(fmt.Sprintf("ChangeFreeze %s has an invalid selector", freeze.Name))
		}
		newMatches, err := policy.Matches(freeze.Spec, req.Namespace, newWorkload.GetLabels())
		if err != nil {
			return admission.Denied(fmt.Sprintf("ChangeFreeze %s has an invalid selector", freeze.Name))
		}
		if !oldMatches && !newMatches {
			continue
		}
		rule, err := g.Evaluator.Rule(ctx, freeze.Spec, now, false)
		if err != nil {
			log.FromContext(ctx).Error(err, "evaluate ChangeFreeze", "name", freeze.Name)
			denied = append(denied, freeze)
			if message == "" {
				message = fmt.Sprintf("rollout blocked: ChangeFreeze %s could not be evaluated", freeze.Name)
			}
			continue
		}
		if reason := rule.Reason(now); reason != "" {
			denied = append(denied, freeze)
			message = fmt.Sprintf("rollout blocked by ChangeFreeze %s: %s", freeze.Name, reason)
		}
	}
	if message == "" {
		return admission.Allowed("no active ChangeFreeze matches this rollout")
	}
	if req.DryRun == nil || !*req.DryRun {
		blocked.Inc()
		if g.Recorder != nil {
			g.Recorder.Eventf(oldWorkload, nil, core.EventTypeWarning, "RolloutBlocked", "ValidateRollout", "%s", message)
		}
		reportCtx, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		for _, freeze := range denied {
			if err := g.record(reportCtx, freeze); err != nil {
				log.FromContext(ctx).Error(err, "record blocked rollout", "name", freeze.Name)
			}
		}
	}
	return admission.Denied(message)
}

func (g *RolloutGuard) record(ctx context.Context, original v1.ChangeFreeze) error {
	return retry.RetryOnConflict(retry.DefaultRetry, func() error {
		var freeze v1.ChangeFreeze
		if err := g.Reader.Get(ctx, client.ObjectKeyFromObject(&original), &freeze); err != nil {
			return client.IgnoreNotFound(err)
		}
		if freeze.UID != original.UID {
			return nil
		}
		freeze.Status.BlockedChanges++
		return g.Client.Status().Update(ctx, &freeze)
	})
}

func (g *RolloutGuard) decode(req admission.Request, old bool) (client.Object, *core.PodTemplateSpec, error) {
	raw := req.Object
	if old {
		raw = req.OldObject
	}
	switch req.Kind.Kind {
	case "Deployment":
		var obj apps.Deployment
		return &obj, &obj.Spec.Template, g.Decoder.DecodeRaw(raw, &obj)
	case "StatefulSet":
		var obj apps.StatefulSet
		return &obj, &obj.Spec.Template, g.Decoder.DecodeRaw(raw, &obj)
	case "DaemonSet":
		var obj apps.DaemonSet
		return &obj, &obj.Spec.Template, g.Decoder.DecodeRaw(raw, &obj)
	default:
		return nil, nil, nil
	}
}
