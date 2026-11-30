// Command cacao runs the Candy server with its WebUI.
package main

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/rock339/cacao-go/internal/api"
	"github.com/rock339/cacao-go/internal/candy"
	"github.com/rock339/cacao-go/internal/geoip"
	"github.com/rock339/cacao-go/internal/logging"
	"github.com/rock339/cacao-go/internal/store"
	"github.com/rock339/cacao-go/internal/web"
)

// Version is the Cacao Go refactor release. It can be overridden at build time.
var Version = "0.2.1"

func main() {
	var (
		listen       = flag.String("listen", "", "listen address (default :443 with TLS certificates, otherwise :80)")
		storageDir   = flag.String("storage", ".", "storage directory")
		logLevel     = flag.String("loglevel", "info", "log level: debug, info, warn, error")
		trustProxy   = flag.Bool("trust-proxy", false, "trust X-Forwarded-For/X-Real-IP/X-Forwarded-Host from a reverse proxy")
		trustedHosts = flag.String("trusted-hosts", "", "comma-separated extra Host values accepted in Origin checks")
		showVer      = flag.Bool("version", false, "print version and exit")
	)
	flag.Parse()
	if *showVer {
		fmt.Println("cacao " + Version)
		return
	}

	logger := logging.New(*logLevel)
	st, err := store.Open(*storageDir)
	if err != nil {
		logger.Error("open storage", "error", err)
		os.Exit(1)
	}
	defer func() {
		if err := st.Close(); err != nil {
			logger.Warn("close storage", "error", err)
		}
	}()
	if err := st.EnsureSchema(context.Background()); err != nil {
		logger.Error("initialize schema", "error", err)
		os.Exit(1)
	}
	if users, err := st.Users(context.Background()); err == nil && len(users) == 0 {
		logger.Warn("no users exist; the first registration becomes the administrator",
			"recommendation", "register immediately or restrict public access during initialization")
	}

	geo := geoip.New(*storageDir, st, logger)
	runtime := candy.NewRuntime(st, geo, logger)
	runtime.TrustProxy = *trustProxy
	runtime.TrustedHosts = splitHosts(*trustedHosts)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := runtime.Start(ctx); err != nil {
		logger.Error("start runtime", "error", err)
		os.Exit(1)
	}
	geo.Start(ctx)
	defer geo.Shutdown()
	defer runtime.Stop()

	certFile, keyFile, tlsEnabled := findTLSFiles(*storageDir, logger)
	if tlsEnabled {
		// Fail fast with a clear message instead of starting an unusable TLS
		// listener when the selected certificate and key do not belong together.
		if _, err := tls.LoadX509KeyPair(certFile, keyFile); err != nil {
			logger.Error("invalid TLS certificate/key pair", "certificate", certFile, "key", keyFile, "error", err)
			os.Exit(1)
		}
	}
	secure := tlsEnabled
	server := &api.Server{
		Store:        st,
		Runtime:      runtime,
		Geo:          geo,
		Logger:       logger,
		TrustProxy:   *trustProxy,
		TrustedHosts: splitHosts(*trustedHosts),
		Secure:       secure,
		Web:          web.Handler(),
	}
	httpServer := &http.Server{
		Addr:              listenAddress(*listen, tlsEnabled),
		Handler:           server.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      6 * time.Minute,
		IdleTimeout:       120 * time.Second,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelWarn),
	}
	if tlsEnabled {
		httpServer.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	}

	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := httpServer.Shutdown(shutdownCtx); err != nil {
			logger.Warn("shutdown http server", "error", err)
		}
	}()

	logger.Info("starting cacao", "version", Version, "listen", httpServer.Addr, "tls", tlsEnabled, "storage", *storageDir)
	if tlsEnabled {
		err = httpServer.ListenAndServeTLS(certFile, keyFile)
	} else {
		err = httpServer.ListenAndServe()
	}
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		logger.Error("http server stopped", "error", err)
		os.Exit(1)
	}
	logger.Info("cacao stopped")
}

// splitHosts parses a comma-separated Host list, dropping empty entries.
func splitHosts(value string) []string {
	var hosts []string
	for _, part := range strings.Split(value, ",") {
		if host := strings.TrimSpace(part); host != "" {
			hosts = append(hosts, host)
		}
	}
	return hosts
}

func listenAddress(configured string, tlsEnabled bool) string {
	if configured != "" {
		return configured
	}
	if tlsEnabled {
		return ":443"
	}
	return ":80"
}

// findTLSFiles selects a deterministic certificate/key pair from storageDir.
// A matching basename is preferred; otherwise the first sorted files are used.
func findTLSFiles(dir string, logger *slog.Logger) (certFile, keyFile string, ok bool) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", "", false
	}
	var certs, keys []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		switch strings.ToLower(filepath.Ext(entry.Name())) {
		case ".crt":
			certs = append(certs, entry.Name())
		case ".key":
			keys = append(keys, entry.Name())
		}
	}
	sort.Strings(certs)
	sort.Strings(keys)
	if len(certs) == 0 || len(keys) == 0 {
		return "", "", false
	}
	for _, cert := range certs {
		base := strings.TrimSuffix(cert, filepath.Ext(cert))
		for _, key := range keys {
			if strings.TrimSuffix(key, filepath.Ext(key)) == base {
				logger.Info("using TLS certificate", "certificate", cert, "key", key)
				return filepath.Join(dir, cert), filepath.Join(dir, key), true
			}
		}
	}
	logger.Warn("TLS certificate and key do not share a basename; using first sorted pair",
		"certificate", certs[0], "key", keys[0])
	return filepath.Join(dir, certs[0]), filepath.Join(dir, keys[0]), true
}
