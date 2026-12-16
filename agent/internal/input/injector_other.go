//go:build !windows && (!darwin || !cgo)

package input

// Input injection is available only on Windows and macOS with cgo.
func NewInjector() Injector { return nil }
