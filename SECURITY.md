# Security policy

## Report a vulnerability

Do not open a public issue. Use **Report a vulnerability** on the Security tab
of this repository. If that is not available, write to support@preloop.ai and
ask for a private channel before you send details.

Include the version (`ina --version`), the system, the steps to reproduce and
the effect. Use synthetic data. Do not send credentials, customer data or
private reports.

## Scope

In scope are the CLI, the installer, the control pack format and the CI
integrations in this repository. Reports about the hosted service at ina.sh
can use the same channel.

`testdata/pentest/vulnapp` and the programs in
`internal/pentest/testdata/benchmark` are vulnerable on purpose and are out of
scope.

## Release signing key

The [source repository](https://github.com/preloop/Ina) and [ina.sh](https://ina.sh)
are two channels. Use the fingerprint published here to authenticate
`public.pem` from ina.sh before verifying a release.

```sh
openssl pkey -pubin -in public.pem -outform DER | shasum -a 256
```

The SHA-256 fingerprint of the DER-encoded SubjectPublicKeyInfo is

```text
fb3a005958d1365d1eb316a63e4ce74c27f09078e7d55265361b00d6a428e3b7
```

If the fingerprint differs, stop.

## Supported versions

Ina is in beta. Fixes go into the latest version only.
