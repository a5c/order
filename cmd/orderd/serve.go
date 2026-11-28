package main

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/a5c/order/internal/api"
	"github.com/a5c/order/internal/certs"
	"github.com/a5c/order/internal/config"
	"github.com/a5c/order/internal/secrets"
	"github.com/a5c/order/internal/storage"
	"github.com/a5c/order/internal/version"
	"github.com/a5c/order/internal/webui"
)

func versionString() string { return version.Version }

func serve(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	dataDir := fs.String("data-dir", "", "controller data directory")
	listen := fs.String("listen", "", "listen address (default "+config.DefaultListen+")")
	httpMode := fs.Bool("http", false, "serve plain HTTP on a loopback address")
	tlsMode := fs.Bool("tls", false, "force HTTPS even if config.json says otherwise")
	if err := fs.Parse(args); err != nil {
		return fmt.Errorf("%w: %s", errUsage, err.Error())
	}
	if *httpMode && *tlsMode {
		return fmt.Errorf("%w: choose either --http or --tls", errUsage)
	}
	dir, cfg, err := loadConfig(*dataDir)
	if err != nil {
		return err
	}
	if *listen != "" {
		cfg.Listen = *listen
	}
	switch {
	case *httpMode:
		cfg.TLS = false
	case *tlsMode:
		cfg.TLS = true
	}
	if err := config.ValidateListen(cfg.Listen, cfg.TLS); err != nil {
		return err
	}
	if err := config.Save(cfg); err != nil {
		return err
	}
	st, err := storage.Open(context.Background(), config.DBPath(dir), cfg.ControllerName)
	if err != nil {
		return err
	}
	defer st.Close()
	vault, err := secrets.Open(dir)
	if err != nil {
		return err
	}
	apiSrv := &api.Server{
		Store: st, Vault: vault, Version: version.Version,
		TLS: cfg.TLS, SecureCookie: cfg.TLS,
	}
	root := http.NewServeMux()
	root.Handle("/api/", apiSrv.Handler())
	root.Handle("/", spaHandler())
	srv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           root,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	scheme := "https"
	var certFile, keyFile string
	if cfg.TLS {
		mat, err := certs.Ensure(dir)
		if err != nil {
			return err
		}
		certFile, keyFile = mat.CertFile, mat.KeyFile
		srv.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12}
		log.Printf("tls certificate fingerprint sha256 %s", mat.Fingerprint)
	} else {
		scheme = "http"
	}
	ln, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		return err
	}
	errCh := make(chan error, 1)
	go func() {
		var serveErr error
		if cfg.TLS {
			serveErr = srv.ServeTLS(ln, certFile, keyFile)
		} else {
			serveErr = srv.Serve(ln)
		}
		if serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			errCh <- serveErr
		}
	}()
	n, _ := st.UserCount(context.Background())
	log.Printf("orderd %s", version.Version)
	log.Printf("data directory: %s", dir)
	log.Printf("controller %s role %s", st.ControllerID(), st.Role())
	log.Printf("listening on %s://%s", scheme, cfg.Listen)
	if cfg.TLS {
		log.Printf("the certificate is self-signed; a browser will warn until you continue or trust cert.pem")
	}
	if n == 0 {
		log.Printf("no admin yet; open the URL to create one, or run: orderd init-admin --username admin --password-file FILE")
	}
	log.Printf("destructive operations: disabled until an admin enables them")
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	go func() {
		tick := time.NewTicker(15 * time.Second)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-tick.C:
				if _, _, err := st.ExpireLeases(context.Background(), now); err != nil {
					log.Printf("expire job leases: %v", err)
				}
				if _, err := st.EnqueueDueBackups(context.Background(), now); err != nil {
					log.Printf("schedule backups: %v", err)
				}
			}
		}
	}()
	defer stop()
	select {
	case <-ctx.Done():
	case err := <-errCh:
		stop()
		return err
	}
	log.Printf("shutting down")
	shCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return srv.Shutdown(shCtx)
}

func loadConfig(flagDir string) (string, config.Config, error) {
	dir := flagDir
	if dir == "" {
		dir = os.Getenv("ORDER_DATA_DIR")
	}
	var err error
	if dir == "" {
		dir, err = config.DefaultDataDir()
		if err != nil {
			return "", config.Config{}, err
		}
	}
	cfg, err := config.Ensure(dir)
	if err != nil {
		return "", config.Config{}, err
	}
	return cfg.DataDir, cfg, nil
}

func spaHandler() http.Handler {
	sub, err := fs.Sub(webui.Dist, "dist")
	if err != nil {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "dashboard is not embedded", http.StatusInternalServerError)
		})
	}
	fileServer := http.FileServer(http.FS(sub))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			name := strings.TrimPrefix(r.URL.Path, "/")
			if f, err := sub.Open(name); err == nil {
				_ = f.Close()
				fileServer.ServeHTTP(w, r)
				return
			}
		}
		r2 := r.Clone(r.Context())
		r2.URL.Path = "/"
		fileServer.ServeHTTP(w, r2)
	})
}
