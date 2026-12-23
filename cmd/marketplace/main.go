package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"golang.org/x/net/http2"
	"golang.org/x/net/http2/h2c"

	"github.com/reportportal/service-marketplace/internal/analytics"
	"github.com/reportportal/service-marketplace/internal/auth"
	"github.com/reportportal/service-marketplace/internal/catalogue"
	"github.com/reportportal/service-marketplace/internal/cdn"
	"github.com/reportportal/service-marketplace/internal/config"
	"github.com/reportportal/service-marketplace/internal/httpapi"
	"github.com/reportportal/service-marketplace/internal/license"
	"github.com/reportportal/service-marketplace/internal/lifecycle"
	"github.com/reportportal/service-marketplace/internal/publish"
	"github.com/reportportal/service-marketplace/internal/storage"
)

func newHTTPServer(addr string, handler http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           h2c.NewHandler(handler, &http2.Server{}),
		ReadHeaderTimeout: 10 * time.Second,
	}
}

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("config: %v", err)
	}
	for _, w := range cfg.Warnings() {
		log.Printf("WARNING config: %s", w)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var store storage.ObjectStore
	var localStore *storage.LocalStore
	switch cfg.StorageType {
	case config.StorageLocal:
		localStore, err = storage.NewLocalStore(cfg.StorageLocalRoot, cfg.CDNBaseURL, cfg.StorageSigningSecret)
		if err != nil {
			log.Fatalf("local storage: %v", err)
		}
		store = localStore
	case config.StorageGCS:
		gcs, err := storage.NewGCSStore(ctx, cfg.GCSBucket, cfg.GCSPrivateBucket, cfg.CDNBaseURL, cfg.StorageSigningSecret)
		if err != nil {
			log.Fatalf("gcs storage: %v", err)
		}
		store = gcs
	default:
		log.Fatalf("unsupported storage type: %s", cfg.StorageType)
	}

	invalidator := cdn.Invalidator(&cdn.LogInvalidator{URLMap: cfg.CDNURLMap, Logger: log.Default()})
	if cfg.CDNURLMap != "" {
		invalidator = &cdn.GCPInvalidator{URLMap: cfg.CDNURLMap, Project: cfg.GCPProject, Logger: log.Default()}
	}

	pub := &publish.Service{Store: store, Invalidator: invalidator}
	cat := &catalogue.Service{Store: store}
	lc := &lifecycle.Service{Store: store, Invalidator: invalidator, Publisher: pub}
	lic := &license.Service{Store: store}
	ga := &analytics.GA4Client{MeasurementID: cfg.GA4MeasurementID, APISecret: cfg.GA4APISecret, Logger: log.Default()}

	denylist := auth.NewDenylist(store)
	sessions := auth.NewSessionManager(cfg.JWTSecret, cfg.JWTIssuer, cfg.JWTTTLSeconds, denylist)
	admin := auth.NewAdminAuthenticator(cfg.AdminLoginEnabled, cfg.AdminUsername, cfg.AdminPasswordHash)
	gh := &auth.GitHubOAuth{
		ClientID:     cfg.GitHubOAuthClientID,
		ClientSecret: cfg.GitHubOAuthClientSecret,
		Org:          cfg.GitHubOAuthOrg,
		AllowedTeam:  cfg.GitHubOAuthAllowedTeam,
		RedirectURL:  cfg.GitHubOAuthRedirectURL,
		Sessions:     sessions,
		States:       auth.NewOAuthStateStore(),
	}
	oidc := &auth.PublishOIDCVerifier{
		Audience:       cfg.PublishOIDCAudience,
		AllowedSources: cfg.PublishOIDCAllowedSources,
		GitLabIssuer:   cfg.PublishOIDCGitLabIssuer,
		GitLabJWKSURL:  cfg.PublishOIDCGitLabJWKSURL,
		GitLabKeySet:   cfg.PublishOIDCGitLabJWKS,
	}

	lc.StartOrphanCleanup(ctx, cfg.OrphanCleanupInterval)

	cdnCheck := &httpapi.CDNSelfCheck{Store: store, Disabled: !cfg.CDNSelfCheck, Logger: log.Default()}

	srv := httpapi.NewServer(httpapi.Deps{
		Config:     cfg,
		Store:      store,
		LocalStore: localStore,
		Catalogue:  cat,
		Publish:    pub,
		Lifecycle:  lc,
		License:    lic,
		Analytics:  ga,
		Sessions:   sessions,
		AdminAuth:  admin,
		GitHub:     gh,
		OIDC:       oidc,

		CDNSelfCheck: cdnCheck,
	})

	httpServer := newHTTPServer(cfg.HTTPAddr, srv.Handler())

	go func() {
		log.Printf("service-marketplace listening on %s (storage=%s)", cfg.HTTPAddr, store.Type())
		if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("http: %v", err)
		}
	}()

	// Probes the public host in the background; it must not delay or fail startup.
	go cdnCheck.Run(ctx)

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop

	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer shutdownCancel()
	_ = httpServer.Shutdown(shutdownCtx)
}
