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

case "${1:-}" in
  build)
    out="$2"
    rm -f "$out"
    [[ "$(uname -s)" == Linux ]] || exit 0
    if ! command -v cargo >/dev/null 2>&1; then
      echo ">> no Rust toolchain: the experimental small Claude idle helper is left out; projmux does not need it"
    elif cargo build --release --locked --manifest-path "$manifest"; then
      mkdir -p "$(dirname "$out")"
      cp "$CARGO_TARGET_DIR/release/projmux-idle-helper" "$out"
      echo ">> built $out"
    else
      echo ">> the experimental small Claude idle helper did not build and is left out; projmux does not need it"
    fi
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
    for target in "${TARGETS[@]}"; do
      static_build "$target"
    done
    # As it is released, and with every process fixture's helper handing over.
    PROJMUX_TEST_IDLE_HELPER="$CARGO_TARGET_DIR/$(uname -m)-unknown-linux-musl/release/projmux-idle-helper" \
      "${GO:-go}" test "$root/internal/app" -count=1 -run '^Test(ClaudeProcess|ProcessClaude|ClaudeIdle|ClaudeRelay|HostLost)'
    ;;
  *)
    echo "usage: scripts/idle-helper.sh build OUT | toolchain | test" >&2
    exit 2
    ;;
esac
