//go:build !lean_ffi

package aero

// NativeFFIAvailable reports whether the optional Lean 4 C-ABI bridge is linked.
// In default pure-Go builds (CGO_ENABLED=0), this is always false.
func NativeFFIAvailable() bool {
	return false
}
