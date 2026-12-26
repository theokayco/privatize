//go:build !darwin && !linux

package filter

import "path/filepath"

// The filter runs on a Mac and on Linux; elsewhere block uses the hosts file.

func Dir() string                         { return filepath.Join("C:\\", "ProgramData", "Privatize", "Filter") }
func BinaryPath() string                  { return filepath.Join(Dir(), "privatize.exe") }
func SocketPath() string                  { return filepath.Join(Dir(), "filter.sock") }
func ListenAddr() string                  { return "127.0.0.1:53" }
func LogPath() string                     { return "" }
func Supported() error                    { return ErrUnsupported }
func FlushCache()                         {}
func socketGroup() int                    { return -1 }
func filterIP() string                    { return "127.0.0.1" }
func serviceRunning() bool                { return false }
func installService() error               { return ErrUnsupported }
func restartService() error               { return ErrUnsupported }
func removeService() error                { return nil }
func pointSystem(*State) error            { return ErrUnsupported }
func restoreSystem(State) error           { return nil }
func systemPointed() (bool, string)       { return false, "" }
func recordSystem(*State) error           { return nil }
func discoverUpstreams(st State) []string { return st.Upstreams }
func trustCA(string) error                { return ErrUnsupported }
func untrustCA(string) error              { return nil }
func addPageAddress() error               { return ErrUnsupported }
func removePageAddress()                  {}

// The counter isn't available here.
func CounterDir() string           { return filepath.Join("C:\\", "ProgramData", "Privatize", "Counter") }
func CounterBinary() string        { return filepath.Join(CounterDir(), "privatize.exe") }
func CounterSocket() string        { return filepath.Join(CounterDir(), "counter.sock") }
func installCounterService() error { return ErrUnsupported }
func removeCounterService() error  { return nil }
