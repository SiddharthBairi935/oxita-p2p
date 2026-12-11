package main

import (
	"context"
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
	if dsn := os.Getenv("DATABASE_URL"); dsn != "" {
		storeCtx, storeCancel := context.WithTimeout(context.Background(), 15*time.Second)
		store, err := p2p.OpenPostgresStore(storeCtx, dsn)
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
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case now := <-ticker.C:
				// Remove expired sessions even when no new sessions are being created.
				p2pServer.DeleteExpiredSessions(now)
			case <-ctx.Done():
				return
			}
		}
	}()
	go func() {
		log.Printf("Oxita P2P signaling service listening on %s", addr)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("HTTP server failed: %v", err)
		}
	}()
	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		log.Printf("graceful shutdown failed: %v", err)
	}
}
