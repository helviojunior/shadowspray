package dockerx

import (
	"context"
	dockerassets "github.com/helviojunior/shadowspray/docker"
	"github.com/helviojunior/shadowspray/pkg/spraydb"
	"testing"
	"time"
)

func TestLiveBuild(t *testing.T) {
	h := &spraydb.DockerHost{Kind: spraydb.HostLocal}
	cli, err := BuildClient(h)
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Minute)
	defer cancel()
	built, err := EnsureImage(ctx, cli, dockerassets.TrevorSpray, dockerassets.TrevorSprayRoot, "shadowspray/trevorspray:0.0.0-dev")
	if err != nil {
		t.Fatalf("BUILD ERROR: %v", err)
	}
	t.Logf("BUILD OK built=%v", built)
}
