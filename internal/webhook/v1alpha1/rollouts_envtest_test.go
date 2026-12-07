package v1alpha1

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	v1 "github.com/ahmershahdev/calendargate/api/v1alpha1"
	apps "k8s.io/api/apps/v1"
	core "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/utils/ptr"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/envtest"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"
	"sigs.k8s.io/controller-runtime/pkg/webhook"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"
)

func TestRolloutAdmission(t *testing.T) {
	assets := os.Getenv("KUBEBUILDER_ASSETS")
	if assets == "" {
		t.Skip("make test sets KUBEBUILDER_ASSETS for the webhook integration test")
	}
	ctrl.SetLogger(zap.New(zap.UseDevMode(true)))
	scheme := runtime.NewScheme()
	for _, add := range []func(*runtime.Scheme) error{v1.AddToScheme, apps.AddToScheme, core.AddToScheme} {
		must(t, add(scheme))
	}
	root := filepath.Join("..", "..", "..")
	environment := &envtest.Environment{
		Scheme: scheme, BinaryAssetsDirectory: assets, ErrorIfCRDPathMissing: true,
		ControlPlaneStartTimeout: 2 * time.Minute,
		CRDDirectoryPaths:        []string{filepath.Join(root, "config", "crd", "bases")},
		WebhookInstallOptions: envtest.WebhookInstallOptions{
			Paths: []string{filepath.Join(root, "config", "webhook", "manifests.yaml")},
		},
	}
	cfg, err := environment.Start()
	must(t, err)
	t.Cleanup(func() { must(t, environment.Stop()) })
	api, err := client.New(cfg, client.Options{Scheme: scheme})
	must(t, err)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	t.Cleanup(cancel)
	host := environment.WebhookInstallOptions
	mgr, err := ctrl.NewManager(cfg, ctrl.Options{
		Scheme: scheme, Metrics: metricsserver.Options{BindAddress: "0"},
		WebhookServer: webhook.NewServer(webhook.Options{Host: host.LocalServingHost, Port: host.LocalServingPort, CertDir: host.LocalServingCertDir}),
	})
	must(t, err)
	server := mgr.GetWebhookServer()
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	server.Register(RolloutPath, &admission.Webhook{Handler: &RolloutGuard{
		Client: api, Reader: api, Decoder: admission.NewDecoder(scheme), Now: func() time.Time { return now },
	}})
	done := make(chan struct{})
	var managerErr error
	go func() {
		defer close(done)
		managerErr = mgr.Start(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
		must(t, managerErr)
	})
	for probeErr := server.StartedChecker()(nil); probeErr != nil; probeErr = server.StartedChecker()(nil) {
		select {
		case <-done:
			t.Fatalf("webhook manager exited during startup: %v", managerErr)
		case <-ctx.Done():
			t.Fatalf("webhook did not start: %v: %v", probeErr, ctx.Err())
		case <-time.After(100 * time.Millisecond):
		}
	}
	must(t, api.Create(ctx, &core.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "production"}}))
	freeze := &v1.ChangeFreeze{ObjectMeta: metav1.ObjectMeta{Name: "winter"}, Spec: v1.ChangeFreezeSpec{
		ExtraDates: []v1.Date{"2026-12-24"},
		Selector:   &v1.Selector{Namespaces: []string{"production"}, LabelSelector: &metav1.LabelSelector{MatchLabels: map[string]string{"protected": "true"}}},
	}}
	must(t, api.Create(ctx, freeze))
	if freeze.Spec.Action != v1.Block {
		t.Fatalf("default action = %q", freeze.Spec.Action)
	}

	labels := map[string]string{"protected": "true"}
	selector := &metav1.LabelSelector{MatchLabels: labels}
	pod := core.PodTemplateSpec{
		ObjectMeta: metav1.ObjectMeta{Labels: labels},
		Spec:       core.PodSpec{Containers: []core.Container{{Name: "app", Image: "example.invalid/app:1"}}},
	}
	deploy := &apps.Deployment{ObjectMeta: metav1.ObjectMeta{Name: "app", Namespace: "production", Labels: labels},
		Spec: apps.DeploymentSpec{Selector: selector, Template: *pod.DeepCopy()},
	}
	stateful := &apps.StatefulSet{ObjectMeta: metav1.ObjectMeta{Name: "db", Namespace: "production", Labels: labels},
		Spec: apps.StatefulSetSpec{Selector: selector, Template: *pod.DeepCopy(), ServiceName: "db"},
	}
	daemon := &apps.DaemonSet{ObjectMeta: metav1.ObjectMeta{Name: "log", Namespace: "production", Labels: labels},
		Spec: apps.DaemonSetSpec{Selector: selector, Template: *pod.DeepCopy()},
	}
	must(t, api.Create(ctx, deploy))
	must(t, api.Create(ctx, stateful))
	must(t, api.Create(ctx, daemon))
	deploy.Spec.Replicas = ptr.To(int32(2))
	must(t, api.Update(ctx, deploy))
	for _, obj := range []client.Object{deploy, stateful, daemon} {
		switch typed := obj.(type) {
		case *apps.Deployment:
			typed.Spec.Template.Spec.Containers[0].Image = "example.invalid/app:2"
			typed.Labels = nil
		case *apps.StatefulSet:
			typed.Spec.Template.Spec.Containers[0].Image = "example.invalid/app:2"
		case *apps.DaemonSet:
			typed.Spec.Template.Spec.Containers[0].Image = "example.invalid/app:2"
		}
		for _, opts := range [][]client.UpdateOption{{client.DryRunAll}, nil} {
			err := api.Update(ctx, obj, opts...)
			if err == nil || !strings.Contains(err.Error(), "rollout blocked by ChangeFreeze winter") {
				t.Fatalf("expected %T denial, got %v", obj, err)
			}
		}
	}
	must(t, api.Get(ctx, client.ObjectKeyFromObject(freeze), freeze))
	if freeze.Status.BlockedChanges != 3 {
		t.Fatalf("blocked changes = %d", freeze.Status.BlockedChanges)
	}
	freeze.Spec.AllowedDates = []v1.Date{"2026-12-24"}
	must(t, api.Update(ctx, freeze))
	must(t, api.Update(ctx, deploy))
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
