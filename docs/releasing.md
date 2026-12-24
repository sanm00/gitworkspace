# Release guide

版本标签触发检查并创建 GitHub Release 草稿。维护者核对内容后手动发布。仅本地验证时执行下方构建命令即可，无需创建或推送标签。

## Prepare a candidate

1. Check existing remote tags and releases. Choose an unused, increasing version.
   Supported tags are `vX.Y.Z` and `vX.Y.Z-alpha.N`, `vX.Y.Z-beta.N` or
   `vX.Y.Z-rc.N`. The examples below use a local test version.
2. Move the relevant [changelog](../CHANGELOG.md) entries to a dated version
   heading and keep an Unreleased section. Check both READMEs, installation
   instructions and compatibility notes. For this rewrite, explain how to
   preserve work from prior versions and identify changes to state and JSON.
3. Review and merge the candidate. Run checks in a clean checkout of the exact
   commit you intend to release.

```sh
go mod tidy -diff
make check
make dist VERSION=v0.0.0-rc.1
python3 tests/install.py dist/v0.0.0-rc.1
```

The packaging script cross-compiles with CGO disabled. Each directory under
`dist/` contains four archives for macOS (`darwin`) and Linux on `amd64` and
`arm64`, plus a checksum manifest. The version comes from the supplied tag.
The installer tests substitute local release files for curl downloads, run the
native binary outside the checkout and compare its installed skill with the source.

```sh
(
  set -eu
  cd dist/v0.0.0-rc.1
  if command -v sha256sum >/dev/null; then
    sha256sum --check SHA256SUMS
  else
    shasum -a 256 -c SHA256SUMS
  fi
  tar -xzf "gws_v0.0.0-rc.1_$(go env GOOS)_$(go env GOARCH).tar.gz" gws
  test "$(./gws --version)" = "gws v0.0.0-rc.1"
  ./gws capabilities --json
)
```

## Create and review the draft

1. After approval, create an annotated tag on the reviewed commit and push
   only that tag. Protect release tags so only maintainers can create them.
2. The [CI workflow](../.github/workflows/ci.yml) runs the test matrix and archive
   checks. Only pushing a new matching tag can start the draft job. It validates the
   tag, rebuilds the archives and uploads them with `SHA256SUMS`. Pre-release
   tags produce a pre-release draft. Manual CI runs only check the code.
3. Confirm the draft points to the intended commit. Download all five assets
   into an empty directory, verify the checksums and test the native binary as
   above using the actual tag. Review generated notes, add migration guidance
   and verify the pre-release flag before publishing manually.
4. If a run fails, inspect the tag, logs and any partial draft before retrying.
   Never move a published tag. Issue a new version for corrections.
