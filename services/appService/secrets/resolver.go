// Package secrets chooses where appService's *_secret names are resolved.
// Both the service and the one-shot jobs use it, so the deployed path
// (Secret Manager) is identical for every process.
package secrets

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	_ "chjpcoj.com.innerlamp/pkg/secrets/gcp" // registers the gcp provider

	pkgsecrets "chjpcoj.com.innerlamp/pkg/secrets"
	appConfig "chjpcoj.com.innerlamp/services/appService/config"
)

const (
	// ProviderEnv selects the resolver: "gcp" reads Secret Manager; unset/empty
	// is the dev plaintext resolver.
	ProviderEnv = "SECRETS_PROVIDER"
	// ProjectEnv names the project holding the secrets when ProviderEnv=gcp.
	ProjectEnv = "GOOGLE_CLOUD_PROJECT"
	// Timeout bounds every Secret Manager call.
	Timeout = 5 * time.Second
	// CloudRunEnv is set by Cloud Run services (K_SERVICE).
	CloudRunEnv = "K_SERVICE"
	// CloudRunJobEnv is set by Cloud Run Jobs instead of K_SERVICE.
	CloudRunJobEnv = "CLOUD_RUN_JOB"
	// CloudRunExecutionEnv is set on every Cloud Run Job execution.
	CloudRunExecutionEnv = "CLOUD_RUN_EXECUTION"
)

// New resolves the configured secret getter. An unknown provider is an error,
// never a silent fallback to dev secrets: a typo must not ship plaintext.
func New(ctx context.Context, rawConfig []byte) (appConfig.SecretGetter, func(), error) {
	provider := strings.ToLower(strings.TrimSpace(os.Getenv(ProviderEnv)))
	switch provider {
	case "":
		// Cloud Run services set K_SERVICE, Jobs set CLOUD_RUN_JOB (and every
		// execution sets CLOUD_RUN_EXECUTION). Any of them means production:
		// never fall back to the dev plaintext map.
		for _, env := range []string{CloudRunEnv, CloudRunJobEnv, CloudRunExecutionEnv} {
			if name := strings.TrimSpace(os.Getenv(env)); name != "" {
				return nil, nil, fmt.Errorf("%s is required on Cloud Run (%s=%q); refusing dev secrets",
					ProviderEnv, env, name)
			}
		}
		mock, err := appConfig.NewMockSecretGetterFromYAML(rawConfig)
		if err != nil {
			return nil, nil, fmt.Errorf("load dev secrets: %w", err)
		}
		return mock, func() {}, nil

	case string(pkgsecrets.ProviderGCP):
		projectID := strings.TrimSpace(os.Getenv(ProjectEnv))
		if projectID == "" {
			return nil, nil, fmt.Errorf("%s is required when %s=gcp", ProjectEnv, ProviderEnv)
		}
		client, err := pkgsecrets.New(&pkgsecrets.Config{
			Provider: pkgsecrets.ProviderGCP,
			Timeout:  Timeout,
			GCP:      &pkgsecrets.GCPConfig{ProjectID: projectID, UseDefaultCredentials: true},
		})
		if err != nil {
			return nil, nil, fmt.Errorf("create GCP secret client: %w", err)
		}
		if err := client.Connect(ctx); err != nil {
			_ = client.Close()
			return nil, nil, fmt.Errorf("connect GCP Secret Manager: %w", err)
		}
		return client, func() { _ = client.Close() }, nil

	default:
		return nil, nil, fmt.Errorf("unsupported %s=%q (supported: gcp, empty for dev)", ProviderEnv, provider)
	}
}
