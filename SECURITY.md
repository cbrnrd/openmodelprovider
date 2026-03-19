# Security Policy

## Supported Versions

Only the latest release on the `main` branch is supported with security updates.

## Reporting a Vulnerability

If you discover a security vulnerability in OpenModelProvider, please report it responsibly:

- **Email:** [security@cbrnrd.com](mailto:security@cbrnrd.com)
- **GitHub:** Open a [private security advisory](https://github.com/cbrnrd/openmodelprovider/security/advisories/new)

Please include the following in your report:

- A clear description of the vulnerability
- Steps to reproduce the issue
- An assessment of the potential impact

### Response Timeline

- **Acknowledgment:** Within 48 hours of receiving your report
- **Assessment:** Within 7 business days we will provide an initial assessment and expected timeline for a fix

## Disclosure Policy

We follow a **coordinated disclosure** process:

- We will work with the reporter to agree on a disclosure timeline.
- We will credit the reporter in the advisory and release notes unless they decline.
- We ask that you do not publicly disclose the vulnerability until a fix has been released and the agreed-upon timeline has elapsed.

## Security Best Practices

OpenModelProvider implements the following security measures:

- **No secrets in code** — All sensitive values are loaded from configuration or environment variables; no secrets are committed to the repository.
- **TLS support** — The server supports TLS for encrypted communication.
- **Authentication** — Multiple authentication mechanisms are supported: Bearer tokens, mutual TLS (mTLS), and OAuth2/JWT.
- **RBAC** — Role-based access control for fine-grained authorization.
- **Rate limiting** — Configurable rate limiting to prevent abuse.
- **Request validation** — All incoming requests are validated before processing.
- **Panic recovery** — The server recovers from panics to prevent crashes from leaking information or causing denial of service.
