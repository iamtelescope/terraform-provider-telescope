# Changelog

The versions follow [Semantic Versioning](https://semver.org): a change that breaks a configuration, a state or an import ID comes only with a new major version.

## Unreleased

The first release. It needs Terraform or OpenTofu 1.11 or later and Telescope 1.2.0 or later.

- Resources for connections, sources, saved views, roles, role bindings, groups, users, service accounts, API tokens, OAuth grants, guardrails and system settings.
- Data sources for the same objects, the permissions, the identity of the provider and the version of the server.
- Secrets of connections are write-only arguments: they never go into the state.
