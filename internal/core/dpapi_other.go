//go:build !windows

package core

func protectSecret(plain string) string           { return plain }
func unprotectSecret(stored string) (string, error) { return stored, nil }
