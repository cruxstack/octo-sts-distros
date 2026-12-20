# octo-sts-distros

Distributions of [Octo-STS](https://github.com/octo-sts/app), a security token
service that trades OIDC tokens for short-lived GitHub App tokens in place of
long-lived PATs, for AWS Lambda and Docker, with a web installer for its
GitHub App.

## Features

- Run Octo-STS on AWS Lambda behind API Gateway, with no servers to patch
- Try it locally with Docker Compose and ngrok
- Create the GitHub App from a web installer that sets its permissions
- Keep the App's credentials in an env file, in files, or in SSM Parameter Store
- Pass secrets to the Lambda functions as SSM parameter ARNs
- Accept more than one token audience while callers move to a new hostname
- Refuse trust policies that don't pin a GitHub App, when you require it

## How it works

Octo-STS runs as two services, both built on the upstream octo-sts/app
packages:

- The STS takes an OIDC token, such as a GitHub Actions or cloud workload
  token, checks it against a trust policy in the target repository or the
  org's policy repository, and returns a GitHub App installation token scoped
  to that policy.
- The webhook service receives the GitHub App's webhooks and checks trust
  policy changes in pull requests. With the installer enabled, it also serves
  `/setup`, which creates the GitHub App from a manifest and saves its
  credentials.

On Lambda each service is its own function: API Gateway routes `/sts/*` to the
STS and `/webhook`, `/setup`, `/callback` and `/healthz` to the webhook
function. Both functions accept HTTP API (payload format 2.0) and REST API
(payload format 1.0) events. In Docker, Caddy splits the same paths between
two containers. For GCP Cloud Run, use octo-sts/app directly.

See the upstream guide to
[setting up workload trust](https://github.com/octo-sts/app#setting-up-workload-trust)
for trust policies. Upstream octo-sts/app is licensed under Apache-2.0. This is
an independent project, not affiliated with or endorsed by Chainguard or the
octo-sts/app maintainers.

## Usage

[terraform-aws-octo-sts-serverless](https://github.com/cruxstack/terraform-aws-octo-sts-serverless)
deploys both functions behind an API Gateway REST API, building them from a
release of this repository:

```hcl
module "octo_sts" {
  source = "github.com/cruxstack/terraform-aws-octo-sts-serverless?ref=v2.x.x"

  name = "octo-sts"

  github_app_config = {
    app_id      = "123456"
    private_key = var.github_app_private_key
  }

  custom_domain_config = {
    domain_name     = "sts.example.com"
    certificate_arn = "arn:aws:acm:us-east-1:123456789012:certificate/12345678-1234-1234-1234-123456789012"
    zone_id         = "Z0123456789ABCDEFGHIJ"
  }
}
```

Leave out `app_id` and `private_key` and enable the module's installer to
create the GitHub App from `/setup` instead.
[distros/aws-lambda](distros/aws-lambda/README.md) describes the Lambda
functions.

To run it locally, start ngrok on port 9000, then:

```bash
cd distros/docker
cp .env.example .env
docker compose up --build   # then open https://<ngrok-url>/setup
```

See [distros/docker](distros/docker/README.md) for the full walkthrough.

## Configuration

The services read environment variables, most of them defined by upstream
octo-sts/app. On Lambda, any value may be an SSM Parameter Store ARN, which is
replaced by the parameter's value at startup.

| Variable                             | Service | Description                                                      |
| ------------------------------------ | ------- | ---------------------------------------------------------------- |
| `GITHUB_APP_IDS`                     | both    | GitHub App ID                                                    |
| `GITHUB_APP_PRIVATE_KEY`             | both    | Private key (PEM; `\n` escapes are accepted)                     |
| `APP_SECRET_CERTIFICATE_FILE`        | both    | Or a path to the private key file                                |
| `PORT`                               | both    | Port the server listens on; required, such as `8080`             |
| `ORG_POLICY_REPO`                    | both    | Repository with org-wide trust policies (default: `.github`)     |
| `OCTOSTS_POLICY_DIR`                 | both    | Directory of trust policies (default: `.github/chainguard`)      |
| `LOG_LEVEL`                          | both    | `debug`, `info` (default), `warn`, or `error`                    |
| `LOG_FORMAT`                         | both    | `json` (default) or `text`                                       |
| `STS_DOMAIN`                         | STS     | Domain expected as the token audience; required                  |
| `STS_ADDITIONAL_DOMAINS`             | STS     | More accepted audience domains, comma-separated                  |
| `OCTOSTS_ALLOWED_ISSUERS`            | STS     | OIDC issuers the STS may contact, comma-separated (default: any) |
| `OCTOSTS_REQUIRE_APP_PIN`            | STS     | `true` to refuse trust policies without `app` or `app_pattern`   |
| `GITHUB_WEBHOOK_SECRET`              | webhook | Webhook secret; required                                         |
| `GITHUB_WEBHOOK_ORGANIZATION_FILTER` | webhook | Organizations whose events are processed, comma-separated        |

The installer runs in the webhook service and saves the App's credentials to
the store `STORAGE_MODE` names. Both services read an env file at
`STORAGE_DIR`, when set, for values not already in the environment.

| Variable                       | Description                                                  |
| ------------------------------ | ------------------------------------------------------------ |
| `GITHUB_APP_INSTALLER_ENABLED` | `true` to serve `/setup`                                     |
| `STORAGE_MODE`                 | `envfile` (default), `files`, or `aws-ssm`                   |
| `STORAGE_DIR`                  | Env file or directory for `envfile` and `files` (`./.env`)   |
| `AWS_SSM_PARAMETER_PREFIX`     | Parameter path prefix for `aws-ssm`                          |
| `AWS_SSM_KMS_KEY_ID`           | KMS key for `aws-ssm` (default: AWS managed key)             |
| `GITHUB_ORG`                   | Organization to create the App in; empty for your account    |
| `GITHUB_URL`                   | GitHub Enterprise Server URL (default: `https://github.com`) |

## Development

Requires Go 1.27 or later. The code is two Go modules, `cmd` (the
entrypoints) and `internal` (shared packages).

```bash
make build       # build every binary in cmd
make test-unit   # unit tests in both modules
make lint        # go vet and a gofmt check
```

| Path                 | Contents                                        |
| -------------------- | ----------------------------------------------- |
| `cmd/http-sts`       | STS as an HTTP server                           |
| `cmd/http-app`       | Webhook service and installer as an HTTP server |
| `cmd/lambda-sts`     | STS as a Lambda function                        |
| `cmd/lambda-webhook` | Webhook service and installer on Lambda         |
| `internal/`          | STS, webhook app, installer and config store    |
| `distros/`           | Docker Compose and AWS Lambda distributions     |
| `docs/`              | Architecture and component notes                |

## License

Apache-2.0. See [LICENSE](LICENSE).
