package controller

import (
	"context"
	"testing"
	"time"

	v1 "github.com/ahmershahdev/calendargate/api/v1alpha1"
	apps "k8s.io/api/apps/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func TestOverlappingScalePolicies(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	scheme := runtime.NewScheme()
	for _, add := range []func(*runtime.Scheme) error{apps.AddToScheme, v1.AddToScheme} {
		if err := add(scheme); err != nil {
			t.Fatal(err)
		}
	}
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
	api := fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(first).WithObjects(workload, first, second).Build()
	r := ChangeFreezeReconciler{Client: api, Reader: api, Interval: time.Second}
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
