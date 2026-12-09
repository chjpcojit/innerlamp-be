// Command memorialreminders runs one pass of the hourly memorial reminder job:
// plan unplanned entries, deliver due reminders into the notification inbox,
// roll each plan forward, then push the created rows (best effort).
//
// Cloud Scheduler calls it every hour at minute 0 as a Cloud Run Job; the run is
// safe to repeat because the inbox has a UNIQUE (user_id, idempotency_key) key.
// A failed pass exits non-zero so Cloud Run retries it; a single entry's failure
// does not fail the pass (AC44).
//
// CONFIG_PATH points at the deployed config (default config.dev.yaml locally).
// SECRETS_PROVIDER=gcp + GOOGLE_CLOUD_PROJECT resolve *_secret names from Secret
// Manager; on Cloud Run (CLOUD_RUN_JOB / CLOUD_RUN_EXECUTION set) a missing
// provider is an error rather than a dev-secret fallback.
package main

import (
	"context"
	"log"
	"os"
	"time"
	_ "time/tzdata" // IANA zones in users.timezone; the runtime image may ship none

	pkgconfig "chjpcoj.com.innerlamp/pkg/config"
	"chjpcoj.com.innerlamp/pkg/database"
	_ "chjpcoj.com.innerlamp/pkg/database/postgresql"
	"chjpcoj.com.innerlamp/pkg/logging"
	"chjpcoj.com.innerlamp/pkg/logging/formatter"
	_ "chjpcoj.com.innerlamp/pkg/push/fcm" // registers the fcm driver

	appConfig "chjpcoj.com.innerlamp/services/appService/config"
	"chjpcoj.com.innerlamp/services/appService/pushsetup"
	"chjpcoj.com.innerlamp/services/appService/repository"
	appSecrets "chjpcoj.com.innerlamp/services/appService/secrets"
	"chjpcoj.com.innerlamp/services/appService/usecase"
)

const defaultConfigPath = "services/appService/config/config.dev.yaml"

func main() {
	logger := logging.New(logging.Config{Level: logging.InfoLevel, Formatter: formatter.NewJSON()})

	configPath := os.Getenv("CONFIG_PATH")
	if configPath == "" {
		configPath = defaultConfigPath
	}
	ctx, cancel := context.WithTimeout(context.Background(), 9*time.Minute)
	defer cancel()

	configSource := pkgconfig.LoadSource(configPath)
	rawConfig, err := pkgconfig.LoadYAML(ctx, configSource)
	if err != nil {
		log.Fatalf("load config %s: %v", configPath, err)
	}
	// Same resolver as the service: SECRETS_PROVIDER=gcp reads Secret Manager;
	// empty keeps the dev plaintext map. An unknown provider fails closed.
	secretGetter, releaseSecrets, err := appSecrets.New(ctx, rawConfig)
	if err != nil {
		log.Fatalf("build secret resolver: %v", err)
	}
	defer releaseSecrets()
	cfg, err := appConfig.Load(ctx, configSource, secretGetter)
	if err != nil {
		log.Fatalf("load app config: %v", err)
	}
	if err := cfg.Memorial.Validate(); err != nil {
		log.Fatalf("invalid memorial config: %v", err)
	}
	if err := cfg.Notification.Validate(); err != nil {
		log.Fatalf("invalid notification config: %v", err)
	}

	db, err := database.New(&database.Config{
		Type: database.PostgreSQL, Host: cfg.Database.Host, Port: cfg.Database.Port,
		Username: cfg.Database.Username, Password: cfg.Database.Password,
		Database: cfg.Database.Database, SSLMode: cfg.Database.SSLMode,
	})
	if err != nil {
		log.Fatalf("create database client: %v", err)
	}
	// J-1: config/DB failure exits non-zero, Cloud Run retries the run.
	if err := db.Connect(ctx); err != nil {
		log.Fatalf("connect database: %v", err)
	}
	defer func() { _ = db.Close() }()

	writer := repository.NewNotificationWriter(db)
	store := repository.NewMemorialReminderStore(db, writer)

	sender, err := pushsetup.Build(ctx, cfg.Notification.Push, logger)
	if err != nil {
		log.Fatalf("%v", err)
	}
	dispatcher := usecase.NewNotificationDispatcher(repository.NewNotificationRepository(db),
		repository.NewPushTokenRepository(db), sender, logger, cfg.Notification.Push.Timeout.Duration())

	job := usecase.NewMemorialReminderJob(store, dispatcher, cfg.Memorial, logger).
		WithSessionPruner(repository.NewPushTokenRepository(db))
	// J-8: exit 0 after a completed pass; a returned error is a load/DB failure.
	if _, err := job.Run(ctx, time.Now()); err != nil {
		log.Fatalf("memorial reminders: %v", err)
	}
}
