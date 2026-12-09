package secrets

import (
	"context"
	"strings"
	"testing"
)

const devConfig = "dev_secrets:\n  db_password: x\n"

func TestNew_DevResolverWhenProviderIsEmpty(t *testing.T) {
	t.Setenv(ProviderEnv, "")
	t.Setenv(CloudRunEnv, "")
	getter, release, err := New(context.Background(), []byte(devConfig))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer release()
	if getter == nil {
		t.Fatal("nil getter")
	}
}

func TestNew_GCPRequiresProject(t *testing.T) {
	t.Setenv(ProviderEnv, "gcp")
	t.Setenv(ProjectEnv, "")
	_, _, err := New(context.Background(), nil)
	if err == nil || !strings.Contains(err.Error(), ProjectEnv) {
		t.Fatalf("err = %v, want it to name %s", err, ProjectEnv)
	}
}

func TestNew_RejectsUnknownProvider(t *testing.T) {
	t.Setenv(ProviderEnv, "aws")
	if _, _, err := New(context.Background(), nil); err == nil {
		t.Fatal("New() = nil error for an unknown provider; a typo must not fall back to dev secrets")
	}
}

func TestNew_RefusesDevSecretsOnCloudRun(t *testing.T) {
	for _, env := range []string{CloudRunEnv, CloudRunJobEnv, CloudRunExecutionEnv} {
		t.Run(env, func(t *testing.T) {
			t.Setenv(ProviderEnv, "")
			for _, other := range []string{CloudRunEnv, CloudRunJobEnv, CloudRunExecutionEnv} {
				t.Setenv(other, "")
			}
			t.Setenv(env, "innerlamp-api")
			_, _, err := New(context.Background(), []byte(devConfig))
			if err == nil || !strings.Contains(err.Error(), ProviderEnv) {
				t.Fatalf("err = %v, want it to name %s", err, ProviderEnv)
			}
		})
	}
}
