# UPS CLI

Command-line access to UPS tracking, rating, and shipping APIs.

[![Go Report Card](https://goreportcard.com/badge/github.com/dl-alexandre/UPS-CLI)](https://goreportcard.com/report/github.com/dl-alexandre/UPS-CLI)
[![Go Reference](https://pkg.go.dev/badge/github.com/dl-alexandre/UPS-CLI.svg)](https://pkg.go.dev/github.com/dl-alexandre/UPS-CLI)
[![Release](https://img.shields.io/github/v/release/dl-alexandre/UPS-CLI)](https://github.com/dl-alexandre/UPS-CLI/releases)
[![License](https://img.shields.io/github/license/dl-alexandre/UPS-CLI)](LICENSE)

## Installation

### Homebrew

```bash
brew tap dl-alexandre/tap
brew install ups
```

### Go

```bash
go install github.com/dl-alexandre/UPS-CLI/cmd/ups@latest
```

### Binary download

Download the archive for your platform from the [UPS-CLI releases page](https://github.com/dl-alexandre/UPS-CLI/releases).

## Quick start

Create UPS Developer Portal credentials, then configure them with environment variables:

```bash
export UPS_CLIENT_ID='your-client-id'
export UPS_CLIENT_SECRET='your-client-secret'
export UPS_ENV=sandbox
```

The default environment is production. Set `UPS_ENV=sandbox` while trying the CLI for the first time. You can also save credentials and settings in `~/.config/ups/config.yaml`; protect that file with `chmod 600`.

```bash
# Track one or more packages
ups track 1Z999AA10123456784 1Z999AA10234567895

# Read a newline-delimited list; blank lines and # comments are ignored
ups track --file tracking-numbers.txt --format json

# Report delivery exception activities for a list of packages
ups exceptions --file tracking-numbers.txt --format json

# Compare prices for UPS services returned by the Rating Shop operation
ups rate --from 90210 --to 10001 --weight 5 --compare --format json

# Validate a shipment request without creating a label
ups ship --from 90210 --to 10001 --weight 5 --validate
```

Use `ups --help` or `ups <command> --help` to see all flags. `--raw` prints the UPS JSON response for single tracking, rate, and ship requests.

## Creating shipments

Shipment creation can apply charges. `ups ship --create` requires an account number, a request ID, and both explicit confirmation flags:

```bash
ups ship --from 90210 --to 10001 --weight 5 --account 123456 \
  --create --request-id order-123 \
  --confirm-production --confirm-charge --label-out order-123.pdf
```

Outside the sandbox, `--confirm-production` and `--confirm-charge` are required independently. A general `--yes` or `--no-input` option does not replace either flag. Reuse the same `--request-id` when resolving an ambiguous create failure; UPS may still create duplicate shipments after ambiguous network failures.

## Configuration

The example configuration is in [`config.example.yaml`](config.example.yaml). The UPS-specific settings are:

```yaml
ups:
  client_id: "your-client-id"
  client_secret: "your-client-secret"
  env: "sandbox" # or "production"
  locale: "en_US"

api:
  timeout: 30

cache:
  enabled: true
  ttl: 60m
```

UPS credentials can also be set with `UPS_CLIENT_ID`, `UPS_CLIENT_SECRET`, `UPS_ENV`, and `UPS_LOCALE`. The API base URL defaults from `UPS_ENV`; sandbox uses `https://wwwcie.ups.com/api` and production uses `https://onlinetools.ups.com/api`.

Global options include `--config`, `--timeout`, `--no-cache`, `--cache-dir`, `--verbose`, `--debug`, and `--format` (`table`, `json`, or `markdown`). Use `ups --format json track ...` for machine-readable output; diagnostics and errors are written to stderr.

## Development

Requires Go 1.26 or later.

```bash
go test -p 2 ./...
go build ./cmd/ups
```

The code is organized under `internal/api`, `internal/cli`, `internal/config`, and `internal/output`.

## License

MIT. See [LICENSE](LICENSE).
