#!/usr/bin/env bash
# Builds and checks rust/projmux-idle-helper, the experimental small program
# that waits in an idle Claude Agent's helper's place. Linux only.
set -euo pipefail

# What CI and releases build with. A build from source takes whatever cargo is
# there, and does without the program when there is none: projmux keeps its
# ordinary helper then.
RUST_TOOLCHAIN_PIN=1.100.1
TARGETS=(x86_64-unknown-linux-musl aarch64-unknown-linux-musl)

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
manifest="$root/rust/projmux-idle-helper/Cargo.toml"
export CARGO_TARGET_DIR="${CARGO_TARGET_DIR:-$root/.bin/idle-helper}"

# The linker that comes with Rust links both musl targets on either machine.
static_build() {
  local target="$1"
  RUSTFLAGS="-C linker=rust-lld -C linker-flavor=ld.lld -C link-self-contained=yes" \
    cargo build --release --locked --manifest-path "$manifest" --target "$target"
}

# build_here builds for this machine and copies the program to $1. The target is
# named because cargo's own settings may name another one, and then the program
# would be somewhere else.
build_here() {
  local host
  host="$(cargo -vV | sed -n 's/^host: //p')" && [[ -n "$host" ]] &&
    cargo build --release --locked --manifest-path "$manifest" --target "$host" &&
    mkdir -p "$(dirname "$1")" &&
    cp "$CARGO_TARGET_DIR/$host/release/projmux-idle-helper" "$1"
}

# release_target is the musl target of a GOARCH.
release_target() {
  case "$1" in
    amd64) echo x86_64-unknown-linux-musl ;;
    arm64) echo aarch64-unknown-linux-musl ;;
    *)
      echo "no small idle helper for GOARCH $1" >&2
      return 1
      ;;
  esac
}

case "${1:-}" in
  build)
    out="$2"
    rm -f "$out"
    [[ "$(uname -s)" == Linux ]] || exit 0
    if ! command -v cargo >/dev/null 2>&1; then
      echo ">> no Rust toolchain: the experimental small Claude idle helper is left out; projmux does not need it"
    elif build_here "$out"; then
      echo ">> built $out"
    else
      rm -f "$out"
      echo ">> the experimental small Claude idle helper did not build and is left out; projmux does not need it"
    fi
    ;;
  install)
    # Beside projmux and before it. A source install does without it: projmux
    # that finds none, or one of another version, keeps its ordinary helper.
    built="$2"
    installed="$3/projmux-idle-helper"
    [[ -f "$built" ]] || exit 0
    tmpfile="$installed.tmp.$$"
    if cp "$built" "$tmpfile" && chmod 0755 "$tmpfile" && mv -f "$tmpfile" "$installed"; then
      echo ">> atomically replaced $installed"
    else
      rm -f "$tmpfile"
      echo ">> the experimental small Claude idle helper was not installed; projmux does not need it" >&2
    fi
    ;;
  release)
    # The program as it ships. Unlike a source build, a release without it fails.
    target="$(release_target "$2")"
    static_build "$target"
    install -m 0755 "$CARGO_TARGET_DIR/$target/release/projmux-idle-helper" "$3"
    ;;
  toolchain)
    rustup toolchain install "$RUST_TOOLCHAIN_PIN" --profile minimal --component rustfmt --component clippy \
      --target "$(IFS=,; echo "${TARGETS[*]}")"
    rustup default "$RUST_TOOLCHAIN_PIN"
    ;;
  test)
    cargo fmt --manifest-path "$manifest" --check
    cargo clippy --locked --manifest-path "$manifest" --all-targets -- -D warnings
    cargo test --locked --manifest-path "$manifest"
    for arch in amd64 arm64; do
      "$0" release "$arch" "$CARGO_TARGET_DIR/projmux-idle-helper-$arch"
    done
    # As it is released, and with every process fixture's helper handing over.
    PROJMUX_TEST_IDLE_HELPER="$CARGO_TARGET_DIR/$(uname -m)-unknown-linux-musl/release/projmux-idle-helper" \
      "${GO:-go}" test "$root/internal/app" -count=1 -run '^Test(ClaudeProcess|ProcessClaude|ClaudeIdle|ClaudeRelay|HostLost)'
    ;;
  *)
    echo "usage: scripts/idle-helper.sh build OUT | install BUILT DIR | release GOARCH OUT | toolchain | test" >&2
    exit 2
    ;;
esac
