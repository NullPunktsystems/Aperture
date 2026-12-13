//go:build !race

package app

import "time"

const interactiveApplyBudget = 100 * time.Millisecond
