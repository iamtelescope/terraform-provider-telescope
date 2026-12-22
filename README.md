# Terraform provider for Telescope

Manages the configuration of [Telescope](https://iamtelescope.net) — connections, sources, roles, groups, access, service accounts, users, saved views, guardrails and settings — through its public gRPC API.

- Terraform `1.11` or newer, or OpenTofu `1.11` or newer.
- Telescope `1.2.0` or newer.

The documentation is in [`docs/`](docs/) and on the Terraform Registry.

```terraform
provider "telescope" {
  server = "https://telescope.example.com"
}
```

The token comes from `TELESCOPE_TOKEN`. To get the first one on a new server, run `telescope service-account token terraform --role tlsc-admin` there.

## Development

Needs Go, Docker and Terraform `1.11`+ (or OpenTofu).

```bash
make build       # bin/terraform-provider-telescope
make test        # unit tests
make docs        # regenerate docs/ from the schema and examples/ (commit the result)
make stand-up    # Telescope and Postgres in Docker on localhost:39898 (HTTP) and :39900 (gRPC)
make testacc     # acceptance tests against the stand
make stand-down  # remove the stand and its data
```

The stand runs `ghcr.io/iamtelescope/telescope:latest`. To test against a server built from source, build its image and give it to the stand:

```bash
make -C ../telescope docker-build-server
TELESCOPE_IMAGE=telescope-server:dev make stand-up
```

To try a local build in a configuration, point Terraform at it in `~/.terraformrc`:

```hcl
provider_installation {
  dev_overrides {
    "iamtelescope/telescope" = "/path/to/terraform-provider-telescope/bin"
  }
  direct {}
}
```

## Release

A release is started by hand: Actions, `release`, "Run workflow" with the version (`X.Y.Z` from `main`, or a pre-release `X.Y.Z-rc.1` from any branch). GoReleaser builds and signs the binaries and makes the GitHub release that the registries read.
