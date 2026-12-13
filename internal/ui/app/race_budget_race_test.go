//go:build race

package app

import "time"

// Race detector adds 5-10x instrumentation overhead under parallel package load.
const interactiveApplyBudget = 500 * time.Millisecond
