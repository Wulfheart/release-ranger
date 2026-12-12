# Release Ranger

`rer` reads local Git tags, calculates the next semantic version and can
push an annotated tag for the current commit to `origin`.

## Install

Download the binary for your machine from [GitHub Releases](https://github.com/Wulfheart/release-ranger/releases).
Choose `rer-macos-arm64-*` for Apple Silicon, `rer-macos-amd64-*` for Intel
Macs or `rer-linux-v*` for x86-64 Linux. Git must be on your PATH.

For example, from the download directory on Apple Silicon, replace the
filename with the version you downloaded.

```sh
mkdir -p "$HOME/.local/bin"
install -m 755 rer-macos-arm64-v0.2.4 "$HOME/.local/bin/rer"
export PATH="$HOME/.local/bin:$PATH"
rer version
```

Add the export to your shell profile to keep it across sessions.

## Preview a release

Run these commands inside your Git repository. Fetch tags first if your
local copy is out of date. Every tag must parse as a semantic version.
Without tags, Release Ranger starts at `v0.0.0`.

```sh
git fetch --tags
rer list
rer latest
rer patch --dry-run
```

`latest` uses the first tag from `git tag --sort=-v:refname`, including
prereleases. With `v1.2.3` as the latest tag, the previews produce the following versions.

| Command | Next tag |
| --- | --- |
| `rer major -d` | `v2.0.0` |
| `rer minor -d` | `v1.3.0` |
| `rer patch -d` | `v1.2.4` |
| `rer patch --rc -d` | `v1.2.4-rc.0` |

From `v1.2.4-rc.0`, `patch --rc` advances to `v1.2.4-rc.1` and
`patch` advances to `v1.2.5`.

**Removing `-d` or `--dry-run` creates the tag and immediately pushes it to
`origin`.** A dry run still prints “Created” but leaves Git unchanged.
A failed push can leave the new tag in your local repository.

## Build and test

Use Go 1.21 or later. On macOS use Go 1.23 or later for the linker flag
that adds the UUID required by recent macOS versions.

```sh
go test ./...
mkdir -p build
case "$(uname -s)" in
  Darwin) go build -ldflags="-B gobuildid" -o build/rer . ;;
  *) go build -o build/rer . ;;
esac
./build/rer --help
```

See [AGENTS.md](AGENTS.md) for the worktree and contribution workflow.
