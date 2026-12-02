# Changelog

## Unreleased

- Provider scaffold: connection, session handling and the FastIron platform (unverified against hardware).
- `fastiron_version` data source.
- `fastiron_hostname` resource. Destroying it runs `no hostname`, which reverts to the firmware default.
- `legacy_ssh` provider option (default true) enables the SSH algorithms ICX firmware needs, such as ssh-rsa.
