# Contributing

Development of the Ina client happens in this
[public repository](https://github.com/preloop/Ina) through pull requests. The
hosted service at ina.sh is developed privately and is not part of it.

Open an issue before a large change so that its scope can be agreed first.
Report vulnerabilities as described in [SECURITY.md](SECURITY.md), not in an
issue.

## Set up and test

You need Go 1.26.1 and Git. There are no third-party Go modules and none will
be added. Tests run offline.

```sh
export GOPROXY=off GOWORK=off GOTOOLCHAIN=local CGO_ENABLED=0
gofmt -l cmd internal testdata
go vet ./...
go test ./...
```

`gofmt` must print nothing. Two shell tests cover the integrations:

- `scripts/test-ci.sh` tests the GitHub and GitLab templates. It needs
  OpenSSL 3 or later and `shasum`.
- `scripts/test-installer.sh` tests the release build and the installer. It
  needs macOS as well, and uses a disposable key.

`testdata/pentest/vulnapp` and the programs in
`internal/pentest/testdata/benchmark` are vulnerable on purpose. Never deploy
them. Tune prompts on the open part of the benchmark only, and see
[the benchmark](docs/benchmark.md#the-held-out-part) before you change one.

## Rules for changes

- Use synthetic fixtures. Do not add names, email addresses, credentials,
  private host names or output from real systems.
- Tests must not use the network or call a model provider. Use a fake local
  server.
- Treat repository content, model output and imported files as untrusted data.
  Never execute them.
- Nothing is uploaded without a preview and an explicit answer. Do not add
  telemetry.
- Unknown is never reported as a pass. Do not describe a result as certified,
  audited, secure or compliant.
- Add a test for each behavior change and update the guide in `docs/`.

## License of contributions

Contributions are accepted under the [Apache License 2.0](LICENSE), as
described in section 5 of the license.
