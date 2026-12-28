//go:build !windows

package main

// sealed says whether saved passwords are encrypted. Here only the settings
// file's permissions protect them, and the page says so.
const sealed = false

func seal(b []byte) ([]byte, error)   { return b, nil }
func unseal(b []byte) ([]byte, error) { return b, nil }
