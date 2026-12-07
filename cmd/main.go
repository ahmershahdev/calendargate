package main

import (
	"crypto/tls"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"

	v1 "github.com/ahmershahdev/calendargate/api/v1alpha1"
	"github.com/ahmershahdev/calendargate/internal/controller"
	"github.com/ahmershahdev/calendargate/internal/holidayops"
	"github.com/ahmershahdev/calendargate/internal/policy"
	guard "github.com/ahmershahdev/calendargate/internal/webhook/v1alpha1"
	"k8s.io/apimachinery/pkg/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/healthz"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"
	"sigs.k8s.io/controller-runtime/pkg/webhook"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"
)

func main() {
	if err := run(); err != nil {
		ctrl.Log.WithName("setup").Error(err, "CalendarGate stopped")
		os.Exit(1)
	}
}

func run() error {
	certDir := flag.String("webhook-cert-path", "/tmp/k8s-webhook-server/serving-certs", "Directory containing tls.crt and tls.key")
	webhookPort := flag.Int("webhook-port", 9443, "HTTPS admission webhook port")
	metricsAddr := flag.String("metrics-bind-address", ":8080", "Prometheus listen address, or 0 to disable")
	probeAddr := flag.String("health-probe-bind-address", ":8081", "Address for health and readiness probes")
	leader := flag.Bool("leader-elect", true, "Use Kubernetes lease-based leader election")
	refresh := flag.Duration("calendar-refresh", 6*time.Hour, "How long successful calendar lookups remain cached")
	interval := flag.Duration("reconcile-interval", 20*time.Second, "Maximum interval between policy reconciliations")
	logOptions := zap.Options{}
	logOptions.BindFlags(flag.CommandLine)
	flag.Parse()
	ctrl.SetLogger(zap.New(zap.UseFlagOptions(&logOptions)))
	if *refresh <= 0 || *interval < time.Second {
		return fmt.Errorf("calendar-refresh must be positive and reconcile-interval must be at least one second")
	}
	scheme := runtime.NewScheme()
	if err := clientgoscheme.AddToScheme(scheme); err != nil {
		return err
	}
	if err := v1.AddToScheme(scheme); err != nil {
		return err
	}
	var marketCalendars map[string]string
	if encoded := os.Getenv("HOLIDAYOPS_MARKET_CALENDARS"); encoded != "" {
		if err := json.Unmarshal([]byte(encoded), &marketCalendars); err != nil {
			return fmt.Errorf("HOLIDAYOPS_MARKET_CALENDARS must map market codes to company calendar IDs: %w", err)
		}
	}
	source, err := holidayops.New(os.Getenv("HOLIDAYOPS_URL"), os.Getenv("HOLIDAYOPS_MARKET_URL"), os.Getenv("HOLIDAYOPS_TOKEN"), marketCalendars, *refresh)
	if err != nil {
		return err
	}
	config, err := ctrl.GetConfig()
	if err != nil {
		return err
	}
	server := webhook.NewServer(webhook.Options{
		Port: *webhookPort, CertDir: *certDir,
		TLSOpts: []func(*tls.Config){func(c *tls.Config) {
			c.MinVersion = tls.VersionTLS12
			c.NextProtos = []string{"http/1.1"}
		}},
	})
	manager, err := ctrl.NewManager(config, ctrl.Options{
		Scheme: scheme, WebhookServer: server, LeaderElection: *leader,
		LeaderElectionID:       "controller.calendargate.ahmershah.dev",
		HealthProbeBindAddress: *probeAddr, Metrics: metricsserver.Options{BindAddress: *metricsAddr},
	})
	if err != nil {
		return err
	}
	evaluator := policy.Evaluator{Source: source}
	recorder := manager.GetEventRecorder("calendargate")
	if err := manager.Add(&controller.ChangeFreezeReconciler{
		Client: manager.GetClient(), Reader: manager.GetAPIReader(),
		Evaluator: evaluator, Recorder: recorder, OperatorNamespace: os.Getenv("POD_NAMESPACE"), Interval: *interval,
	}); err != nil {
		return err
	}
	manager.GetWebhookServer().Register(guard.RolloutPath, &admission.Webhook{Handler: &guard.RolloutGuard{
		Reader: manager.GetAPIReader(), Client: manager.GetClient(), Decoder: admission.NewDecoder(scheme),
		Evaluator: evaluator, Recorder: recorder, Now: time.Now,
	}})
	if err := manager.AddHealthzCheck("ping", healthz.Ping); err != nil {
		return err
	}
	if err := manager.AddReadyzCheck("webhook", server.StartedChecker()); err != nil {
		return err
	}
	return manager.Start(ctrl.SetupSignalHandler())
}
