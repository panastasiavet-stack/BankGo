package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	_ "github.com/lib/pq"
	"github.com/sirupsen/logrus"

	"bank-api/internal/config"
	"bank-api/internal/handlers"
	"bank-api/internal/repository"
	"bank-api/internal/router"
	"bank-api/internal/service"
)

func main() {
	cfg := config.Load()
	log := logrus.New()
	log.SetFormatter(&logrus.TextFormatter{FullTimestamp: true})
	level, err := logrus.ParseLevel(cfg.LogLevel)
	if err == nil {
		log.SetLevel(level)
	}

	db, err := sql.Open("postgres", cfg.DatabaseURL)
	if err != nil {
		log.Fatalf("не смогли подготовить подключение к БД: %v", err)
	}
	defer db.Close()

	if err := db.Ping(); err != nil {
		log.Fatalf("БД не отвечает, дальше ехать некуда: %v", err)
	}

	repos := repository.New(db)
	mailer := service.NewSMTPMailer(cfg, log)
	cbr := service.NewCBRClient(http.DefaultClient)
	bank := service.NewBankService(repos, cfg, mailer, cbr, log)

	schedulerStop := make(chan struct{})
	go bank.StartPaymentScheduler(schedulerStop, 12*time.Hour)

	h := handlers.New(bank, log)
	srv := &http.Server{
		Addr:         cfg.HTTPAddr,
		Handler:      router.New(h, bank, cfg),
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 15 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	go func() {
		log.Infof("bank-api слушает %s", cfg.HTTPAddr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("сервер упал: %v", err)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit
	close(schedulerStop)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Errorf("не удалось мягко остановить сервер: %v", err)
	}
}
