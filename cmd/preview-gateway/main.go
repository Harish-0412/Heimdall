package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/heimdall-dev/heimdall/internal/api/v1alpha1"
	"github.com/heimdall-dev/heimdall/internal/controlruntime"
	"github.com/heimdall-dev/heimdall/internal/githubapp"
	"github.com/heimdall-dev/heimdall/internal/previewgateway"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/rest"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func main() {
	if err := run(); err != nil {
		slog.Error("preview gateway stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	listen := flag.String("listen", ":8080", "HTTP listener behind the edge Gateway HTTPS listener")
	namespace := flag.String("agent-namespace", "heimdall-system", "namespace containing API-projected PreviewEnvironments")
	domain := flag.String("base-domain", "", "preview wildcard DNS base domain")
	authHost := flag.String("auth-host", "", "callback hostname under the preview wildcard")
	upstream := flag.String("upstream", "", "private HTTP Gateway Service origin")
	repositories := flag.String("repositories", "", "path to the operator repository registration JSON")
	flag.Parse()
	file, err := os.Open(*repositories)
	if err != nil {
		return errors.New("cannot read preview repository registration")
	}
	defer file.Close()
	doc, err := io.ReadAll(io.LimitReader(file, (256<<10)+1))
	if err != nil || len(doc) > 256<<10 {
		return errors.New("invalid preview repository registration size")
	}
	var repos []githubapp.RepoRef
	dec := json.NewDecoder(bytes.NewReader(doc))
	dec.DisallowUnknownFields()
	if dec.Decode(&repos) != nil || dec.Decode(new(any)) != io.EOF {
		return errors.New("malformed preview repository registration")
	}
	service, err := url.Parse(*upstream)
	if err != nil {
		return errors.New("invalid private Gateway origin")
	}
	// Require a Kubernetes Service DNS name. Protect this inner Gateway with
	// a ClusterIP and an ingress NetworkPolicy allowing only the proxy.
	if !validServiceHost(service.Hostname()) {
		return errors.New("upstream must use an internal Kubernetes Service DNS name")
	}
	key, err := controlruntime.Secret("HEIMDALL_PREVIEW_SESSION_KEY_FILE", 32)
	if err != nil {
		return err
	}
	clientSecret, err := controlruntime.Secret("HEIMDALL_PREVIEW_CLIENT_SECRET_FILE", 1)
	if err != nil {
		return err
	}
	privateKey, err := controlruntime.Secret("HEIMDALL_GITHUB_PRIVATE_KEY_FILE", 64)
	if err != nil {
		return err
	}
	appID, err := strconv.ParseInt(os.Getenv("HEIMDALL_GITHUB_APP_ID"), 10, 64)
	if err != nil {
		return errors.New("invalid GitHub App ID")
	}
	app, err := githubapp.NewClient(githubapp.ClientOptions{AppID: appID, PrivateKey: privateKey})
	if err != nil {
		return err
	}
	identity, err := previewgateway.NewGitHub(os.Getenv("HEIMDALL_PREVIEW_CLIENT_ID"), string(bytes.TrimSpace(clientSecret)), app)
	if err != nil {
		return err
	}
	rc, err := rest.InClusterConfig()
	if err != nil {
		return err
	}
	rc.Timeout = 5 * time.Second
	scheme := runtime.NewScheme()
	if err = v1alpha1.AddToScheme(scheme); err != nil {
		return err
	}
	cluster, err := client.New(rc, client.Options{Scheme: scheme})
	if err != nil {
		return err
	}
	targets, err := previewgateway.NewTargets(cluster, *namespace, repos)
	if err != nil {
		return err
	}
	// Internal requests cannot use the Pod's environment proxy. Browser
	// headers cannot choose the transport or its destination.
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	transport.ResponseHeaderTimeout = 30 * time.Second
	h, err := previewgateway.New(previewgateway.Options{BaseDomain: *domain, AuthHost: *authHost, Upstream: service, Key: key,
		Identity: identity, Resolver: targets, Transport: transport})
	if err != nil {
		return err
	}
	server := &http.Server{Addr: *listen, Handler: h, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 90 * time.Second, MaxHeaderBytes: 32 << 10}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	done := make(chan error, 1)
	go func() { done <- server.ListenAndServe() }()
	select {
	case err = <-done:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		return server.Shutdown(shutdown)
	}
}

func validServiceHost(host string) bool {
	labels := strings.Split(host, ".")
	return len(labels) >= 4 && labels[0] != "" && labels[1] != "" && labels[2] == "svc"
}
