# `tensorast-audit`: Standalone TensorAST Go-Bindings AST Auditor

Offline AST auditor for Aperture's Wave 7 invariants built on the first-party TensorAST Go bindings (`github.com/AdityaVG13/TensorAST/bindings/go` -> `/etc/tensorast/bindings/go`).

## Why an Isolated Go Module?

Aperture's root module keeps `pkg/...`, `cmd/aperture-cli`, `cmd/aperture-mcp`, `cmd/aperture-server`, and `cmd/aperture-datagen` strictly pure Go (`CGO_ENABLED=0`). Because TensorAST's Go bindings use CGo to statically link `/etc/tensorast/target/release/libtensor_ffi.a`, this tool lives in its own isolated module under `tools/tensorast-audit/` so Aperture's root `go.mod` and headless builds remain 100% `CGO_ENABLED=0` clean.

On Linux, `libtensor_ffi.a` is linked statically into the compiled binary, so `go test`, `go run`, and built binaries execute with **zero `LD_LIBRARY_PATH`**.

## Checks

1. **Undo-Wipe Guard (`Check 1`):** S-expression AST query finding any `SetModel(` method call inside `internal/ui/app/wave*_seams*.go` (excluding `*_test.go`), reporting `file:line` and enclosing function name.
2. **Orphan-Panel Detector (`Check 2`):** Extracts all `New*Panel` constructors in `internal/ui/panels/*.go` (excluding `*_test.go`) and cross-checks them against AST call sites across `internal/ui/panels/*.go` and `cmd/aperture/*.go`, flagging unmounted constructors as `ORPHAN` and listing mount call sites for `MOUNTED` panels.
3. **Export Gate Surface Inventory (`Check 3`):** Extracts `Export*` functions and methods in `internal/ui/app/cad_interop.go` and `internal/ui/app/wave*_seams*.go` (excluding `*_test.go`) and inspects their AST call graph for `evalgate`, `CheckExport`, or gated `cad.Export*` calls (including transitive local calls such as `Export*Async` -> `Export*File`), reporting each surface as `GATED` or `UNGATED`.

## Usage

Run from `tools/tensorast-audit/` inside Aperture's Nix devShell (no `LD_LIBRARY_PATH` required):

```bash
# Default aligned table report
GOWORK=off nix develop ../.. --command bash -lc 'cd tools/tensorast-audit && go run . --root ../..'

# Structured JSON output
GOWORK=off nix develop ../.. --command bash -lc 'cd tools/tensorast-audit && go run . --root ../.. --json'

# Strict CI gate (exits 1 on any violation, 0 when clean)
GOWORK=off nix develop ../.. --command bash -lc 'cd tools/tensorast-audit && go run . --root ../.. --strict'

# Static analysis + race-detector tests
GOWORK=off nix develop ../.. --command bash -lc 'cd tools/tensorast-audit && go vet ./... && go test -v -race ./...'
```
