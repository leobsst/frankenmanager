//go:build !darwin && !linux && !windows

package desktop

import "context"

func ask(context.Context, Question) (bool, error) { return false, ErrUnavailable }

func available() bool { return false }
