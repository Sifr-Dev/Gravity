// Package operator builds and runs the Gravity controller manager.
package operator

import (
	"flag"
	"fmt"
	"os"
	"time"

	"go.uber.org/zap/zapcore"
	"k8s.io/apimachinery/pkg/runtime"
	utilruntime "k8s.io/apimachinery/pkg/util/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/healthz"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"

	gravityv1 "github.com/Sifr-Dev/Gravity/api/v1alpha1"
	"github.com/Sifr-Dev/Gravity/internal/controller"
	gravitymetrics "github.com/Sifr-Dev/Gravity/internal/metrics"
)

// Version is the operator's release version. It tracks the current release and
// release builds restamp the exact tag with
// -ldflags "-X github.com/Sifr-Dev/Gravity/internal/operator.Version=v0.2.0".
var Version = "v0.2.0"

// Main runs the controller manager. It is shared by the root command, which
// is what `go install` builds, and by cmd/operator, which the container image
// builds.
func Main() {
	var (
		metricsAddr          string
		probeAddr            string
		enableLeaderElection bool
		prometheusTimeout    time.Duration
		showVersion          bool
	)

	flag.StringVar(&metricsAddr, "metrics-bind-address", ":8081", "Address for the controller metrics endpoint.")
	flag.StringVar(&probeAddr, "health-probe-bind-address", ":8080", "Address for the health probe endpoint.")
	flag.BoolVar(&enableLeaderElection, "leader-elect", false, "Enable leader election for controller manager.")
	flag.DurationVar(&prometheusTimeout, "prometheus-timeout", 10*time.Second, "Timeout for Prometheus API queries.")
	flag.BoolVar(&showVersion, "version", false, "Print the version and exit.")
	opts := zap.Options{Development: false, TimeEncoder: zapcore.ISO8601TimeEncoder}
	opts.BindFlags(flag.CommandLine)
	flag.Parse()

	if showVersion {
		fmt.Println(Version)
		return
	}

	ctrl.SetLogger(zap.New(zap.UseFlagOptions(&opts)))
	setupLog := ctrl.Log.WithName("setup")

	scheme := runtime.NewScheme()
	utilruntime.Must(clientgoscheme.AddToScheme(scheme))
	utilruntime.Must(gravityv1.AddToScheme(scheme))

	mgr, err := ctrl.NewManager(ctrl.GetConfigOrDie(), ctrl.Options{
		Scheme:                 scheme,
		Metrics:                metricsserver.Options{BindAddress: metricsAddr},
		HealthProbeBindAddress: probeAddr,
		LeaderElection:         enableLeaderElection,
		LeaderElectionID:       "gravity.sifr.dev",
	})
	if err != nil {
		setupLog.Error(err, "unable to create manager")
		os.Exit(1)
	}

	provider := gravitymetrics.NewCachedProvider()
	provider.Timeout = prometheusTimeout
	reconciler := controller.NewGravityAppReconciler(
		mgr.GetClient(),
		mgr.GetScheme(),
		mgr.GetEventRecorderFor("gravity-operator"),
		provider,
	)
	if err := reconciler.SetupWithManager(mgr); err != nil {
		setupLog.Error(err, "unable to create controller", "controller", "GravityApp")
		os.Exit(1)
	}

	if err := mgr.AddHealthzCheck("healthz", healthz.Ping); err != nil {
		setupLog.Error(err, "unable to set up health check")
		os.Exit(1)
	}
	if err := mgr.AddReadyzCheck("readyz", healthz.Ping); err != nil {
		setupLog.Error(err, "unable to set up ready check")
		os.Exit(1)
	}

	setupLog.Info("starting Gravity operator", "version", Version, "leaderElection", enableLeaderElection)
	if err := mgr.Start(ctrl.SetupSignalHandler()); err != nil {
		setupLog.Error(err, "manager exited with an error")
		os.Exit(1)
	}
}
