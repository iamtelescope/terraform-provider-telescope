package acctest

import (
	"context"
	"os"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"

	"github.com/iamtelescope/telescope/api/client"

	"github.com/iamtelescope/terraform-provider-telescope/internal/provider"
)

const ManagedBy = "terraform"

var Providers = map[string]func() (tfprotov6.ProviderServer, error){
	"telescope": providerserver.NewProtocol6WithError(provider.New("test")()),
}

func PreCheck(t *testing.T) {
	t.Helper()
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests run only with TF_ACC set: make testacc")
	}
	for _, name := range []string{"TELESCOPE_SERVER", "TELESCOPE_TOKEN"} {
		if os.Getenv(name) == "" {
			t.Fatalf("%s must be set for acceptance tests: run make stand-up, then make testacc", name)
		}
	}
}

var (
	once      sync.Once
	shared    *client.Client
	sharedErr error
)

func Client(t *testing.T) *client.Client {
	t.Helper()
	PreCheck(t)
	once.Do(func() {
		shared, sharedErr = provider.Connect(context.Background(), os.Getenv("TELESCOPE_SERVER"), os.Getenv("TELESCOPE_TOKEN"), false)
	})
	if sharedErr != nil {
		t.Fatalf("connect to the stand: %v", sharedErr)
	}
	return shared
}

func Slug(prefix string) string {
	return tfacctest.RandomWithPrefix("tf-" + prefix)
}
