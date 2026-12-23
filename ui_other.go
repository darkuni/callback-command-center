//go:build !darwin

package main

// runUI opens the page and keeps the app running.
func runUI(open, _ func()) {
	open()
	select {}
}
