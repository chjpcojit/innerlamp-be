package main

import (
	"context"

	appConfig "chjpcoj.com.innerlamp/services/appService/config"
	appSecrets "chjpcoj.com.innerlamp/services/appService/secrets"
)

const (
	// Kept as package constants for the cmd tests; the resolver itself lives in
	// services/appService/secrets so the job binary uses the same rules.
	secretsProviderEnv = appSecrets.ProviderEnv
	secretsProjectEnv  = appSecrets.ProjectEnv
)

// newSecretGetter delegates to the shared resolver (dev or Secret Manager).
func newSecretGetter(ctx context.Context, rawConfig []byte) (appConfig.SecretGetter, func(), error) {
	return appSecrets.New(ctx, rawConfig)
}
