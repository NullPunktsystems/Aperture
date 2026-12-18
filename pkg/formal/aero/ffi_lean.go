//go:build lean_ffi

package aero

/*
#cgo LDFLAGS: -lleanshared
#include <stdint.h>
#include <lean/lean.h>

extern void lean_initialize_runtime_module(void);
extern void lean_io_mark_end_initialization(void);
extern lean_object* initialize_AeroInvariants(uint8_t builtin, lean_object* w);

static int aperture_lean_init_once(void) {
	static int initialized = 0;
	if (!initialized) {
		lean_initialize_runtime_module();
		lean_object* res = initialize_AeroInvariants(1, lean_io_mk_world());
		if (lean_io_result_is_error(res)) {
			lean_dec_ref(res);
			return -1;
		}
		lean_dec_ref(res);
		lean_io_mark_end_initialization();
		initialized = 1;
	}
	return 0;
}
*/
import "C"

import "sync"

var leanInitOnce sync.Once
var leanInitOK bool

// NativeFFIAvailable reports whether the optional Lean 4 C-ABI runtime
// initialized cleanly for AeroInvariants.
func NativeFFIAvailable() bool {
	leanInitOnce.Do(func() {
		leanInitOK = C.aperture_lean_init_once() == 0
	})
	return leanInitOK
}
