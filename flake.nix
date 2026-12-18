{
  description = "Aperture — Industrial Aerospace Engineering IDE, Parametric CAD, Multi-Fidelity Aero & 6-DOF Simulator";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
    flake-utils.url = "github:numtide/flake-utils";
  };

  outputs = { self, nixpkgs, flake-utils }:
    flake-utils.lib.eachDefaultSystem (system:
      let
        pkgs = import nixpkgs { inherit system; };
        isLinux = pkgs.stdenv.hostPlatform.isLinux;

        linuxGuiLibs = with pkgs; [
          wayland
          wayland-protocols
          libxkbcommon
          vulkan-loader
          vulkan-headers
          libGL
          libX11
          libxcb
          libXcursor
          libXfixes
          libXi
          fontconfig
          freetype
        ];
      in {
        devShells.default = pkgs.mkShell {
          name = "aperture-dev";

          nativeBuildInputs = with pkgs; [
            go
            pkg-config
            golangci-lint
            gopls
            glslang
            git
            lean4
          ];

          buildInputs = pkgs.lib.optionals isLinux linuxGuiLibs;

          LD_LIBRARY_PATH = pkgs.lib.optionalString isLinux (pkgs.lib.makeLibraryPath linuxGuiLibs);

          shellHook = ''
            export APERTURE_DEV=1
            mkdir -p "$PWD/.nix-bin"
            cat > "$PWD/.nix-bin/go" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
if [ "''${NULLPUNKT_LINEGUARD_ACTIVE:-0}" != "1" ]; then
  case "''${1:-}" in
    build|install)
      ROOT="$(git rev-parse --show-toplevel 2>/dev/null || pwd)"
      (
        cd "$ROOT"
        find . \
          \( -name .git -o -name .worktrees -o -name .nix-bin -o -name vendor \
             -o -name node_modules -o -name dist -o -name build -o -name .cache \
             -o -name .unslop-anything -o -name third_party -o -name testdata \) -prune \
          -o -type f \
          \( -name '*.go' -o -name '*.ts' -o -name '*.tsx' -o -name '*.js' -o -name '*.jsx' \
             -o -name '*.css' -o -name '*.frag' -o -name '*.vert' -o -name '*.comp' \
             -o -name '*.glsl' -o -name '*.py' -o -name '*.c' -o -name '*.h' \
             -o -name '*.sh' -o -name '*.nix' \) \
          ! -name '*_generated.go' ! -name '*.pb.go' ! -name '*_string.go' \
          -print0 \
        | xargs -0 -r awk '
          FNR > 1000 { over[FILENAME] = FNR }
          END {
            fail = 0
            for (f in over) {
              p = f
              sub(/^\.\//, "", p)
              printf "%s:1001: exceeds max 1000 lines (got %d)\n", p, over[f] > "/dev/stderr"
              fail = 1
            }
            exit fail
          }
        '
      ) || exit 1
      if [ "''${NULLPUNKT_ALLOW_UNSTAMPED_BUILD:-0}" != "1" ]; then
        has_ts=0
        for arg in "$@"; do
          case "$arg" in
            *Gongjang-core/pkg/license.BuildTimestamp=[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]*)
              has_ts=1
              ;;
          esac
        done
        if [ "$has_ts" != "1" ]; then
          echo "FAIL: refusing to build without burned-in license.BuildTimestamp (RFC3339 UTC)!" >&2
          echo "  Pass: -ldflags \"\$NULLPUNKT_BUILD_LDFLAGS\"" >&2
          exit 1
        fi
      fi
      ;;
  esac
fi
exec ${pkgs.go}/bin/go "$@"
EOF
            chmod +x "$PWD/.nix-bin/go"
            export PATH="$PWD/.nix-bin:$PATH"
            export NULLPUNKT_BUILD_TIMESTAMP="''${NULLPUNKT_BUILD_TIMESTAMP:-$(date -u +%Y-%m-%dT%H:%M:%SZ)}"
            export NULLPUNKT_BUILD_LDFLAGS="-X github.com/NullPunktsystems/Gongjang-core/pkg/license.BuildTimestamp=$NULLPUNKT_BUILD_TIMESTAMP"
            if [ -d "$PWD/.githooks" ]; then
              chmod +x "$PWD/.githooks/pre-push" 2>/dev/null || true
              git config core.hooksPath .githooks 2>/dev/null || true
            fi
          '';
        };
      });
}
