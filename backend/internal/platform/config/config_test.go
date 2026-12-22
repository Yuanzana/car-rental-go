package config

import "testing"

func TestLoadSecureDefaults(t *testing.T) {
	t.Setenv("SWAGGER_ENABLED", "")
	t.Setenv("ALLOW_INSECURE_DEV_SECRETS", "")
	cfg := Load()
	if cfg.SwaggerEnabled {
		t.Fatal("SWAGGER_ENABLED should default to false")
	}
	if cfg.AllowInsecureDevSecrets {
		t.Fatal("ALLOW_INSECURE_DEV_SECRETS should default to false")
	}
}
