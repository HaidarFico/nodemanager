package kubernetes

import (
	"testing"

	"github.com/EdgeNet-project/nodemanager/internal/config"
	"github.com/EdgeNet-project/nodemanager/internal/logger"
)

func TestKubernetesProvisioner_Name(t *testing.T) {
	logger := logger.NewNop()
	cfg := &config.Config{}
	p := New(logger, cfg)

	if p.Name() != "kubernetes" {
		t.Errorf("Expected kubernetes, got %s", p.Name())
	}
}
