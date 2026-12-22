package limits_test

import (
	"context"
	"os"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	telescopev1 "github.com/iamtelescope/telescope/api/gen/go/telescope/v1"

	"github.com/iamtelescope/terraform-provider-telescope/internal/acctest"
)

func preCheck(t *testing.T) {
	t.Helper()
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance tests run only with TF_ACC set: make testacc")
	}
	acctest.PreCheck(t)
}

func makeConnection(t *testing.T) string {
	t.Helper()
	c := acctest.Client(t)
	ctx := context.Background()
	slug := acctest.Slug("lim-conn")
	_, err := c.Connections.Create(ctx, &telescopev1.CreateConnectionRequest{Connection: &telescopev1.Connection{
		Slug: slug, Name: slug,
		Config: &telescopev1.Connection_Docker{Docker: &telescopev1.DockerConnection{Address: "unix:///var/run/docker.sock"}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = c.Connections.Delete(ctx, &telescopev1.DeleteConnectionRequest{Slug: slug, IgnoreManager: true})
	})
	return slug
}

func makeSource(t *testing.T, conn string) string {
	t.Helper()
	c := acctest.Client(t)
	ctx := context.Background()
	slug := acctest.Slug("lim-src")
	_, err := c.Sources.Create(ctx, &telescopev1.CreateSourceRequest{Source: &telescopev1.Source{
		Slug: slug, Name: slug, Connection: conn,
		Config: &telescopev1.Source_Docker{Docker: &telescopev1.DockerSource{}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = c.Sources.Delete(ctx, &telescopev1.DeleteSourceRequest{Slug: slug, IgnoreManager: true})
	})
	return slug
}

func makeUser(t *testing.T) string {
	t.Helper()
	name := acctest.Slug("lim-user")
	_, err := acctest.Client(t).Users.Create(context.Background(), &telescopev1.CreateUserRequest{User: &telescopev1.User{Username: name}})
	if err != nil {
		t.Fatal(err)
	}
	return name
}

func makeServiceAccount(t *testing.T) string {
	t.Helper()
	slug := acctest.Slug("lim-sa")
	c := acctest.Client(t)
	_, err := c.ServiceAccounts.Create(context.Background(), &telescopev1.CreateServiceAccountRequest{ServiceAccount: &telescopev1.ServiceAccount{Slug: slug}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = c.ServiceAccounts.Delete(context.Background(), &telescopev1.DeleteServiceAccountRequest{Slug: slug, IgnoreManager: true})
	})
	return slug
}

func seconds(n int64) *durationpb.Duration {
	return durationpb.New(time.Duration(n) * time.Second)
}

func mask(paths ...string) *fieldmaskpb.FieldMask {
	return &fieldmaskpb.FieldMask{Paths: paths}
}
