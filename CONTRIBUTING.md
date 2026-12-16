# Contributing to gws

欢迎用中文或英文提交问题和改进。请先阅读[行为准则](CODE_OF_CONDUCT.md)。安全漏洞请按[安全政策](SECURITY.md)私下报告。开发环境和常用命令见 [README 的开发模式](README.md#开发模式)。

We welcome issues, documentation, tests and code in English or Chinese. Please
follow our [Code of Conduct](CODE_OF_CONDUCT.md). Report vulnerabilities through
the [security policy](SECURITY.md).

## Reproduce a problem

Use a disposable Git repository or an independent clone. Include the exact
commands, versions of Git and gws, OS, expected result and actual result. Note
which branch was checked out and whether the index or working tree was dirty.
Remove private paths and repository data. If a delivery may have succeeded,
preserve the worktrees and inspect the target before trying again.

## Build and test

Fork the repository, clone your fork and create a topic branch. You can develop
gws without installing any previous version. Use macOS or Linux with Go 1.25+,
Make, Git with `rebase --update-refs` support (2.38+), Python 3 and a C
compiler for the Go race detector. The CLI tests set their own Git identity.

```sh
make help
make build
./bin/gws --help
make unit
python3 tests/workflow.py Workflow.test_readme_quickstart
```

Rebuild before running a single Python test. `make e2e` builds first and runs
all CLI scenarios. Before opening a pull request, run the following checks.

```sh
make fmt
go mod tidy -diff
make check
```

`make fmt` edits Go source in place. `make check` checks formatting and runs
`go vet`, Go tests, CLI tests and Go race detection. If a check is unavailable,
describe what you ran and why.

## Where changes belong

| Location | Responsibility |
| --- | --- |
| `cmd/gws` | Program entry and exit status |
| `internal/cli` | Parsing, help, user guidance and JSON envelope |
| `internal/gitworkspace` | Git operations, planning, publication, locks, recovery and state |
| [tests/workflow.py](tests/workflow.py) | End-to-end behavior in temporary repositories |
| [scripts/dist.py](scripts/dist.py) | Release packaging and checksums |

The [design and acceptance matrix](docs/design.zh.md) describes planned
behavior too. Check the [README](README.en.md) for current limits. Scripts
integrate through `gws --json`. Internal Go packages are implementation details.

## Prepare a pull request

- Keep the change focused. For a new workflow, describe the starting refs,
  local edits and desired final history so reviewers can evaluate the design.
- For a fix, add a failing example and show that the fix passes it. For changes
  to delivery or cleanup, check refs, the index, local files and recovery after
  failures. In particular, `--stage` must leave HEAD unchanged and create no commits.
- For CLI changes, test human output and JSON separately. Explain the cause and
  a safe next step. Document changes to exit status, error codes or stored state.
- Update command help, both READMEs and [Unreleased](CHANGELOG.md#unreleased)
  for user-visible changes. Update the design if the intended behavior changes.
- Review your diff for generated files and sensitive data. Include the test
  results in the pull request.

Contributions are distributed under the project's [MIT license](LICENSE).
