//go:build !darwin && !windows

package main

import "errors"

func locked(rules, []string) (int, error) {
	return 0, errors.New("the trial is for macOS and Windows")
}
