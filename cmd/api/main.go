package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"digital-wallet-prototype-go/internal/config"
	"digital-wallet-prototype-go/internal/db"
	"digital-wallet-prototype-go/internal/httpserver"
)

func main() {
	config.LoadDotEnv()
	cfg := config.FromEnv()
	log.Printf("wallet limits (cents, 0=off): deposit daily/weekly %d/%d, withdraw daily/weekly %d/%d; redis=%v",
		cfg.Limits.DailyDepositLimitCents, cfg.Limits.WeeklyDepositLimitCents,
		cfg.Limits.DailyWithdrawLimitCents, cfg.Limits.WeeklyWithdrawLimitCents,
		cfg.Redis.Enabled)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	sqlDB, err := db.Open(cfg.DB)
	if err != nil {
		log.Fatalf("database open failed: %v", err)
	}
	defer sqlDB.Close()

	srv := httpserver.New(cfg, sqlDB)

	go func() {
		log.Printf("listening on %s", cfg.HTTP.Addr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("http server failed: %v", err)
		}
	}()

	go func() {
		t := time.NewTicker(2 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				pingCtx, cancel := context.WithTimeout(context.Background(), 1*time.Second)
				err := db.Ping(pingCtx, sqlDB)
				cancel()
				if err == nil {
					log.Printf("database connected (%s:%s/%s)", cfg.DB.Host, cfg.DB.Port, cfg.DB.Name)
					return
				}
			}
		}
	}()

	<-ctx.Done()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
}

