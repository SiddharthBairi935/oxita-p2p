package main

import (
	"context"
	"crypto/tls"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/SiddharthBairi935/oxita-p2p/signaling-server/internal/p2p"
)

func main() {
	addr := os.Getenv("OXITA_P2P_HTTP_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	p2pServer := p2p.NewFromEnv()
	if err := p2pServer.ValidateConfig(); err != nil {
		log.Fatalf("P2P configuration is invalid: %v", err)
	}
	var store *p2p.PostgresStore
	if dsn := os.Getenv("DATABASE_URL"); dsn != "" {
		storeCtx, storeCancel := context.WithTimeout(context.Background(), 15*time.Second)
		var err error
		store, err = p2p.OpenPostgresStore(storeCtx, dsn)
		if err != nil { log.Fatalf("PostgreSQL initialization failed: %v", err) }
		if err = p2pServer.ConfigureStore(storeCtx, store); err != nil { log.Fatalf("PostgreSQL state load failed: %v", err) }
		storeCancel()
		defer store.Close()
	} else { log.Fatal("DATABASE_URL is required; refusing to start without durable device/session storage") }
	server := &http.Server{
		Addr: addr,
		Handler: p2pServer.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout: 60 * time.Second,
		MaxHeaderBytes: 1 << 20,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go p2pServer.RunCluster(ctx)
	go func() {
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		cleanupTicker := time.NewTicker(5 * time.Minute)
		auditRetentionDays := p2p.EnvPositiveInt("OXITA_P2P_AUDIT_RETENTION_DAYS",365)
		defer cleanupTicker.Stop()
		for {
			select {
			case now := <-ticker.C:
				// Remove expired sessions even when no new sessions are being created.
				p2pServer.DeleteExpiredSessions(now)
			case <-cleanupTicker.C:
				cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 3*time.Second)
				if err := store.DeleteOldRateLimits(cleanupCtx, time.Now().Add(-2*time.Hour)); err != nil {
					log.Printf("rate-limit cleanup failed: %v", err)
				}
				if _,err:=store.PruneAuditBefore(cleanupCtx,time.Now().Add(-time.Duration(auditRetentionDays)*24*time.Hour)); err!=nil { log.Printf("audit retention cleanup failed: %v",err) }
				cleanupCancel()
			case <-ctx.Done():
				return
			}
		}
	}()
	go func() {
		cert,key := os.Getenv("TLS_CERT_FILE"),os.Getenv("TLS_KEY_FILE")
		log.Printf("Oxita P2P signaling service listening on %s", addr)
		var err error
		if cert!="" && key!="" {
			server.TLSConfig=&tls.Config{MinVersion:tls.VersionTLS13}
			err=server.ListenAndServeTLS(cert,key)
		} else if cert!="" || key!="" {
			log.Fatal("TLS_CERT_FILE and TLS_KEY_FILE must be configured together")
		} else {
			log.Printf("WARNING: serving plain HTTP; use TLS termination or configure TLS_CERT_FILE/TLS_KEY_FILE")
			err=server.ListenAndServe()
		}
		if err!=nil && !errors.Is(err,http.ErrServerClosed){log.Fatalf("HTTP server failed: %v",err)}
	}()
	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		log.Printf("graceful shutdown failed: %v", err)
	}
}
